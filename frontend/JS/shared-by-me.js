(function () {
    'use strict';

    const tbody = document.getElementById('sharedByMeTableBody');
    if (!tbody) return;

    const countEl = document.getElementById('sharedByMeCount');
    const alertEl = document.getElementById('sharedByMeAlert');
    const refreshBtn = document.getElementById('refreshSharedByMe');
    const token = localStorage.getItem('token');
    let loadSequence = 0;

    function redirectToLogin() {
        localStorage.removeItem('token');
        localStorage.removeItem('user');
        window.location.replace('login.html');
    }

    if (!token) {
        redirectToLogin();
        return;
    }

    function decodeToken(value) {
        try {
            const parts = value.split('.');
            if (parts.length !== 3) return {};
            let b64 = parts[1].replace(/-/g, '+').replace(/_/g, '/');
            while (b64.length % 4) b64 += '=';
            return JSON.parse(atob(b64));
        } catch {
            return {};
        }
    }

    const claims = decodeToken(token);
    let storedUser = {};
    try {
        storedUser = JSON.parse(localStorage.getItem('user') || '{}') || {};
    } catch {
        storedUser = {};
    }
    const currentUserId = claims.sub || storedUser.id || '';

    const profileEmail = document.getElementById('profileEmail');
    if (profileEmail) profileEmail.textContent = storedUser.email || claims.email || '';

    function normalizeName(value) {
        return String(value || '').trim().toLowerCase();
    }

    // ListResourceAccessorNames includes the owner in user_ids. When the
    // current user's name is available, remove that owner from the display.
    const currentUserLabels = new Set([
        storedUser.email,
        [storedUser.firstName || storedUser.first_name, storedUser.lastName || storedUser.last_name]
            .filter(Boolean).join(' '),
        storedUser.name,
        claims.email
    ].map(normalizeName).filter(Boolean));

    function showAlert(message, type) {
        if (!alertEl) return;
        alertEl.textContent = message;
        alertEl.className = `alert alert-${type || 'danger'} mb-0`;
        alertEl.classList.remove('d-none');
    }

    function clearAlert() {
        if (!alertEl) return;
        alertEl.textContent = '';
        alertEl.className = 'alert d-none mb-0';
    }

    function renderMessage(message, className) {
        tbody.textContent = '';
        const tr = document.createElement('tr');
        const td = document.createElement('td');
        td.colSpan = 5;
        td.className = className || 'text-soft p-3';
        td.textContent = message;
        tr.appendChild(td);
        tbody.appendChild(tr);
    }

    function formatSize(value) {
        const bytes = Number(value);
        if (!Number.isFinite(bytes) || bytes < 0) return '—';
        if (bytes < 1024) return `${bytes} B`;
        if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`;
        if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
        return `${(bytes / 1024 ** 3).toFixed(2)} GB`;
    }

    async function request(url, options) {
        const response = await fetch(url, options);
        const data = await response.json().catch(() => ({}));
        if (!response.ok) {
            if (response.status === 401) redirectToLogin();
            throw new Error(data.message || `Request failed (HTTP ${response.status}).`);
        }
        return data;
    }

    function withTrailingSlash(folderPath) {
        return folderPath.endsWith('/') ? folderPath : folderPath + '/';
    }

    async function listFolder(folderPath) {
        const params = new URLSearchParams();
        if (folderPath) params.set('path', folderPath);
        // The existing GET gateway route expects the token in the query.
        params.set('token', token);
        return request(`/api/storage/files?${params.toString()}`);
    }

    async function collectItems() {
        const items = [];
        const seenItems = new Set();
        const visitedFolders = new Set(['']);
        const warnings = [];

        async function visit(folderPath) {
            let data;
            try {
                data = await listFolder(folderPath);
            } catch (err) {
                if (!folderPath) throw err;
                warnings.push(err.message);
                return;
            }

            const files = Array.isArray(data.files) ? data.files : [];
            for (const item of files) {
                if (!item || !item.path) continue;

                if (!seenItems.has(item.path)) {
                    seenItems.add(item.path);
                    items.push(item);
                }

                if (item.isDirectory) {
                    const childPath = withTrailingSlash(item.path);
                    if (!visitedFolders.has(childPath)) {
                        visitedFolders.add(childPath);
                        await visit(childPath);
                    }
                }
            }
        }

        await visit('');
        return { items, warnings };
    }

    async function getSharedItem(item) {
        const metadataPath = item.isDirectory ? withTrailingSlash(item.path) : item.path;
        const data = await request('/api/storage/file/metadata/composed', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': `Bearer ${token}`
            },
            body: JSON.stringify({ path: metadataPath })
        });

        const metadata = data.metadata || {};
        // The scan starts in the current user's drive. Do not accidentally
        // list another owner's resource if an API returns an unexpected path.
        if (currentUserId && metadata.userId && metadata.userId !== currentUserId) return null;

        const accessors = data.accessors || {};
        const userNames = (Array.isArray(accessors.userNames) ? accessors.userNames : [])
            .map(value => String(value || '').trim()).filter(Boolean);
        const groupNames = (Array.isArray(accessors.groupNames) ? accessors.groupNames : [])
            .map(value => String(value || '').trim()).filter(Boolean);
        const rawTargets = Array.isArray(accessors.targets) ? accessors.targets : [];
        const targets = rawTargets.map(target => {
            const value = target && typeof target === 'object' ? target : {};
            const id = String(value.id || value.targetId || '').trim();
            const name = String(value.name || value.targetName || value.label || '').trim();
            return {
                id,
                name: name || 'Unknown recipient',
                kind: String(value.kind || '').trim().toLowerCase()
            };
        }).filter(target => target.id && target.id !== currentUserId);

        // The composed response contains the owner plus direct user
        // accessors. More than one user, or any group, means it is shared.
        // Targets with IDs also let the UI offer recipient-specific revocation.
        const hasAdditionalUserAccess = userNames.length > 1 ||
            targets.some(target => target.kind === 'user');
        const hasGroupAccess = groupNames.length > 0 ||
            targets.some(target => target.kind === 'group');
        if (!hasAdditionalUserAccess && !hasGroupAccess && targets.length === 0) return null;

        return {
            id: item.id || metadata.id || '',
            name: metadata.name || item.name || item.path,
            path: item.path || metadata.path || '',
            isDirectory: Boolean(item.isDirectory || metadata.mimeType === 'application/x-directory'),
            size: item.size !== undefined ? item.size : metadata.size,
            hasAdditionalUserAccess,
            userNames: userNames.filter(name => !currentUserLabels.has(normalizeName(name))),
            groupNames,
            targets
        };
    }

    async function mapLimit(items, limit, mapper) {
        const results = new Array(items.length);
        let nextIndex = 0;

        async function worker() {
            while (nextIndex < items.length) {
                const index = nextIndex++;
                results[index] = await mapper(items[index], index);
            }
        }

        const workerCount = Math.min(limit, items.length);
        await Promise.all(Array.from({ length: workerCount }, () => worker()));
        return results;
    }

    function makeTextCell(text, className) {
        const td = document.createElement('td');
        if (className) td.className = className;
        td.textContent = text;
        return td;
    }

    function makeNameCell(item) {
        const td = document.createElement('td');
        const wrapper = document.createElement('div');
        wrapper.className = 'file-name';

        const iconWrap = document.createElement('span');
        iconWrap.className = `icon ${item.isDirectory ? 'folder' : 'doc'}`;
        const icon = document.createElement('i');
        icon.className = `bi ${item.isDirectory ? 'bi-folder-fill' : 'bi-file-earmark-fill'}`;
        iconWrap.appendChild(icon);

        const textWrap = document.createElement('div');
        textWrap.appendChild(document.createTextNode(item.name || 'Untitled'));
        const subtitle = document.createElement('small');
        subtitle.textContent = 'Shared by you';
        textWrap.appendChild(subtitle);

        wrapper.appendChild(iconWrap);
        wrapper.appendChild(textWrap);
        td.appendChild(wrapper);
        return td;
    }

    function makeAccessCell(item) {
        const td = document.createElement('td');

        if (item.hasAdditionalUserAccess || item.groupNames.length === 0) {
            const users = document.createElement('div');
            const names = item.userNames.length ? item.userNames.join(', ') : 'Other users';
            users.textContent = `Users: ${names}`;
            td.appendChild(users);
        }

        if (item.groupNames.length) {
            const groups = document.createElement('div');
            groups.className = 'text-soft';
            groups.textContent = `Groups: ${item.groupNames.join(', ')}`;
            td.appendChild(groups);
        }

        return td;
    }

    function makeRevokeCell(item) {
        const td = document.createElement('td');
        td.className = 'file-actions';

        const template = document.getElementById('revokeAccessDropdownTemplate');
        const templateDropdown = template && template.content.firstElementChild;
        const targets = (Array.isArray(item.targets) ? item.targets : [])
            .filter(target => target && target.id);

        if (!templateDropdown || !item.id || targets.length === 0) {
            td.textContent = '—';
            td.title = 'Recipient IDs are required for revocation';
            return td;
        }

        const dropdown = templateDropdown.cloneNode(true);
        const toggle = dropdown.querySelector('[data-bs-toggle="dropdown"]');
        const menu = dropdown.querySelector('.dropdown-menu');
        const resourceLabel = item.name || 'resource';
        const actionsLabel = `Actions for ${resourceLabel}`;

        toggle.setAttribute('aria-label', actionsLabel);
        toggle.title = actionsLabel;
        menu.setAttribute('aria-label', `Access revocation for ${resourceLabel}`);

        for (const target of targets) {
            const targetName = target.name || 'recipient';
            const label = `Revoke access for ${targetName}`;
            const listItem = document.createElement('li');
            const button = document.createElement('button');

            button.type = 'button';
            button.className = 'dropdown-item text-danger revoke-access-button';
            button.dataset.resourceId = item.id;
            button.dataset.targetId = target.id;
            button.dataset.targetLabel = targetName;
            button.setAttribute('aria-label', label);
            button.title = label;

            // Use a text node for the recipient name so API data is never
            // injected as HTML.
            const icon = document.createElement('i');
            icon.className = 'bi bi-person-x me-2';
            icon.setAttribute('aria-hidden', 'true');
            button.appendChild(icon);
            button.appendChild(document.createTextNode(label));

            button.addEventListener('click', async () => {
                button.disabled = true;
                try {
                    await revokeAccess(item.id, target.id, targetName);
                } catch (err) {
                    showAlert(err.message || 'Failed to revoke access.', 'danger');
                } finally {
                    button.disabled = false;
                }
            });
            listItem.appendChild(button);
            menu.appendChild(listItem);
        }

        td.appendChild(dropdown);
        return td;
    }

    function renderSharedItems(items) {
        tbody.textContent = '';
        if (!items.length) {
            renderMessage('You have not shared any files or folders yet.', 'text-soft p-3');
            return;
        }

        items.sort((a, b) => (Number(b.isDirectory) - Number(a.isDirectory)) ||
            String(a.name).localeCompare(String(b.name)));

        for (const item of items) {
            const tr = document.createElement('tr');
            tr.appendChild(makeNameCell(item));
            tr.appendChild(makeTextCell(
                item.isDirectory ? 'Folder' : `File · ${formatSize(item.size)}`,
                'd-none d-md-table-cell text-soft'
            ));
            tr.appendChild(makeAccessCell(item));
            const pathCell = makeTextCell(item.path || '—', 'd-none d-lg-table-cell text-soft');
            pathCell.style.wordBreak = 'break-all';
            tr.appendChild(pathCell);
            tr.appendChild(makeRevokeCell(item));
            tbody.appendChild(tr);
        }
    }

    async function loadSharedByMe() {
        const sequence = ++loadSequence;
        if (refreshBtn) refreshBtn.disabled = true;
        clearAlert();
        if (countEl) countEl.textContent = '—';
        renderMessage('Loading shared resources…', 'text-soft p-3');

        try {
            const collected = await collectItems();
            if (sequence !== loadSequence) return;

            const results = await mapLimit(collected.items, 4, async item => {
                try {
                    return { item: await getSharedItem(item) };
                } catch (err) {
                    return { error: err.message };
                }
            });
            if (sequence !== loadSequence) return;

            const sharedItems = results.filter(result => result.item).map(result => result.item);
            const warningCount = collected.warnings.length +
                results.filter(result => result.error).length;

            renderSharedItems(sharedItems);
            if (countEl) {
                countEl.textContent = sharedItems.length === 0
                    ? 'No shared resources'
                    : `${sharedItems.length} ${sharedItems.length === 1 ? 'resource' : 'resources'}`;
            }
            if (warningCount) {
                showAlert(
                    `${warningCount} ${warningCount === 1 ? 'resource could' : 'resources could'} not be checked. Try refreshing.`,
                    'warning'
                );
            }
        } catch (err) {
            if (sequence !== loadSequence) return;
            renderMessage(`Failed to load shared resources: ${err.message}`, 'text-danger p-3');
            if (countEl) countEl.textContent = '—';
            showAlert(err.message || 'Failed to load shared resources.', 'danger');
        } finally {
            if (sequence === loadSequence && refreshBtn) refreshBtn.disabled = false;
        }
    }

    if (refreshBtn) refreshBtn.addEventListener('click', loadSharedByMe);
    window.addEventListener('files-changed', loadSharedByMe);
    loadSharedByMe();

    async function revokeAccess(resourceId, targetId, targetLabel = 'this recipient') {
        if (!resourceId || !targetId) {
            throw new Error('Both resource ID and target ID are required.');
        }

        const confirmed = window.confirm(
            `Revoke access for ${targetLabel || 'this recipient'}?`
        );
        if (!confirmed) return false;

        const currentToken = localStorage.getItem('token');
        if (!currentToken) {
            redirectToLogin();
            return false;
        }

        const data = await request(
            `/api/storage/share/${encodeURIComponent(resourceId)}/${encodeURIComponent(targetId)}`,
            {
                method: 'DELETE',
                headers: { 'Authorization': `Bearer ${currentToken}` }
            }
        );

        // The page listens for this event and reloads the shared resources.
        window.dispatchEvent(new CustomEvent('files-changed'));
        return data;
    }
})();
