#!/bin/bash

# Exit immediately if a command exits with a non-zero status
set -e

echo "Seeding Cassandra notifications database..."

# Check if the container is running
if [ ! "$(docker ps -q -f name=filesify-cassandra)" ]; then
    echo "Error: filesify-cassandra container is not running."
    echo "Please start your docker compose stack first."
    exit 1
fi

docker exec -i filesify-cassandra cqlsh <<'EOF'
CREATE KEYSPACE IF NOT EXISTS filesify
  WITH replication = {'class': 'SimpleStrategy', 'replication_factor': 1};

DROP TABLE IF EXISTS filesify.notifications;

CREATE TABLE filesify.notifications (
    user_id text,
    created_at timestamp,
    notification_id uuid,
    actor_user_id text,
    body text,
    channel text,
    is_read boolean,
    resource_id text,
    resource_type text,
    title text,
    type text,
    PRIMARY KEY (user_id, created_at, notification_id)
) WITH CLUSTERING ORDER BY (created_at DESC, notification_id ASC)
    AND additional_write_policy = '99p'
    AND bloom_filter_fp_chance = 0.01
    AND caching = {'keys': 'ALL', 'rows_per_partition': 'NONE'}
    AND cdc = false
    AND comment = ''
    AND compaction = {'class': 'org.apache.cassandra.db.compaction.SizeTieredCompactionStrategy', 'max_threshold': '32', 'min_threshold': '4'}
    AND compression = {'chunk_length_in_kb': '16', 'class': 'org.apache.cassandra.io.compress.LZ4Compressor'}
    AND memtable = 'default'
    AND crc_check_chance = 1.0
    AND default_time_to_live = 0
    AND extensions = {}
    AND gc_grace_seconds = 864000
    AND max_index_interval = 2048
    AND memtable_flush_period_in_ms = 0
    AND min_index_interval = 128
    AND read_repair = 'BLOCKING'
    AND speculative_retry = '99p';

INSERT INTO filesify.notifications (user_id, created_at, notification_id, type, channel, title, body, is_read, actor_user_id, resource_id, resource_type)
VALUES ('6b0320e232560f3e141ca111','2026-11-24 11:00:00+0000',a1b2c3d4-0001-0000-0000-000000000001,'share','in_app','Folder shared with you','Noti Fication (notification@mail.com) shared the folder "notificationtestfolder" with you.',false,'6b056a949525ebba698bd2fa','notificationtestfolder/','folder');

INSERT INTO filesify.notifications (user_id, created_at, notification_id, type, channel, title, body, is_read, actor_user_id, resource_id, resource_type)
VALUES ('6b0320e232560f3e141ca111','2026-11-24 10:30:00+0000',a1b2c3d4-0001-0000-0000-000000000002,'new_version','in_app','File updated','Noti Fication uploaded a new version of "report.pdf" in a folder shared with you.',false,'6b056a949525ebba698bd2fa','notificationtestfolder/report.pdf','file');

INSERT INTO filesify.notifications (user_id, created_at, notification_id, type, channel, title, body, is_read, actor_user_id, resource_id, resource_type)
VALUES ('6b0320e232560f3e141ca111','2026-11-24 09:00:00+0000',a1b2c3d4-0001-0000-0000-000000000003,'share','in_app','Folder shared with you','Noti Fication shared "older-folder" with you.',true,'6b056a949525ebba698bd2fa','older-folder/','folder');

SELECT * FROM filesify.notifications;
EOF

echo "✅ Notifications seeded successfully!"