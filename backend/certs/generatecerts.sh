#!/bin/bash
# Generate a root CA and one certificate per service for internal mTLS.
# Works on Linux and on Windows under Git Bash (see MSYS_* guards below).

set -e

# Git Bash / MSYS would otherwise rewrite arguments like "/CN=..." into
# Windows paths ("C:/Program Files/Git/CN=..."). Disabling that conversion
# is a no-op on Linux.
export MSYS_NO_PATHCONV=1
export MSYS2_ARG_CONV_EXCL='*'

cd "$(dirname "$0")"

SERVICES="api-gateway user-service data-storage-service notification-service mail-service sharing-service"

echo "Generating Root CA..."
openssl genrsa -out ca.key 4096
openssl req -new -x509 -days 3650 -key ca.key -out ca.crt \
  -subj "/CN=FileSify-CA" \
  -addext "basicConstraints=critical,CA:TRUE" \
  -addext "keyUsage=critical,keyCertSign,cRLSign"

echo "Generating Service Certificates..."
for service in $SERVICES; do
    echo "Generating cert for $service..."

    openssl genrsa -out "$service.key" 2048
    openssl req -new -key "$service.key" -out "$service.csr" \
      -subj "/CN=$service"

    # Per-service SAN file: each cert is only valid for its own service
    # name and localhost.
    extfile="$service-san.cnf"
    cat > "$extfile" <<EOF
[v3_req]
basicConstraints = CA:FALSE
keyUsage = digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth, clientAuth
subjectAltName = DNS:$service, DNS:localhost
EOF

    openssl x509 -req -in "$service.csr" -CA ca.crt -CAkey ca.key \
      -CAcreateserial -out "$service.crt" -days 365 \
      -extfile "$extfile" -extensions v3_req

    rm -f "$extfile"
done

rm -f *.csr ca.srl
echo "All certificates generated successfully!"