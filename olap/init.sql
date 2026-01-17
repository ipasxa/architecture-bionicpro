CREATE DATABASE IF NOT EXISTS reports_db;

USE reports_db;

CREATE TABLE IF NOT EXISTS user_prosthesis_reports (
    user_id String,
    prosthesis_id String,
    report_date Date,
    usage_count UInt32,
    total_usage_minutes UInt32,
    avg_battery_level Float32,
    commands_executed UInt32,
    last_activity DateTime,
    data_period_start DateTime,
    data_period_end DateTime,
    created_at DateTime DEFAULT now()
) ENGINE = MergeTree()
PARTITION BY toYYYYMM(report_date)
ORDER BY (user_id, prosthesis_id, report_date);

CREATE TABLE users_kafka (
    id String,
    email String,
    name String,
    created_at DateTime,
    updated_at DateTime,
    _kafka_offset UInt64,
    _kafka_topic String,
    _kafka_partition UInt64,
    _kafka_timestamp DateTime
) ENGINE = Kafka
SETTINGS
    kafka_broker_list = 'kafka:9092',
    kafka_topic_list = 'crm_db.public.users',
    kafka_group_name = 'clickhouse_users_consumer',
    kafka_format = 'JSONEachRow',
    kafka_row_delimiter = '\n',
    kafka_num_consumers = 1,
    kafka_max_block_size = 1048576;

CREATE TABLE prostheses_kafka (
    id String,
    user_id String,
    model String,
    manufacture_date Date,
    created_at DateTime,
    updated_at DateTime,
    _kafka_offset UInt64,
    _kafka_topic String,
    _kafka_partition UInt64,
    _kafka_timestamp DateTime
) ENGINE = Kafka
SETTINGS
    kafka_broker_list = 'kafka:9092',
    kafka_topic_list = 'crm_db.public.prostheses',
    kafka_group_name = 'clickhouse_prostheses_consumer',
    kafka_format = 'JSONEachRow',
    kafka_row_delimiter = '\n',
    kafka_num_consumers = 1,
    kafka_max_block_size = 1048576;

CREATE TABLE telemetry_kafka (
    prosthesis_id String,
    timestamp DateTime64(6, 'UTC'),
    battery_level Float32,
    _kafka_offset UInt64,
    _kafka_topic String,
    _kafka_partition UInt64,
    _kafka_timestamp DateTime
) ENGINE = Kafka
SETTINGS
    kafka_broker_list = 'kafka:9092',
    kafka_topic_list = 'telemetry_db.public.telemetry_data',
    kafka_group_name = 'clickhouse_telemetry_consumer',
    kafka_format = 'JSONEachRow',
    kafka_row_delimiter = '\n',
    kafka_num_consumers = 1,
    kafka_max_block_size = 1048576;

CREATE TABLE IF NOT EXISTS users_target (
    id String,
    email String,
    name String,
    created_at DateTime,
    updated_at DateTime,
    _kafka_offset UInt64,
    _kafka_topic String,
    _kafka_partition UInt64,
    _kafka_timestamp DateTime
) ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (id)
SETTINGS index_granularity = 8192;

CREATE TABLE IF NOT EXISTS prostheses_target (
    id String,
    user_id String,
    model String,
    manufacture_date Date,
    created_at DateTime,
    updated_at DateTime,
    _kafka_offset UInt64,
    _kafka_topic String,
    _kafka_partition UInt64,
    _kafka_timestamp DateTime
) ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (id, user_id)
SETTINGS index_granularity = 8192;

CREATE TABLE IF NOT EXISTS telemetry_target (
    prosthesis_id String,
    timestamp DateTime64(6, 'UTC'),
    battery_level Float32,
    _kafka_offset UInt64,
    _kafka_topic String,
    _kafka_partition UInt64,
    _kafka_timestamp DateTime
) ENGINE = MergeTree()
PARTITION BY toYYYYMM(timestamp)
ORDER BY (prosthesis_id, timestamp);

CREATE MATERIALIZED VIEW mv_users TO users_target AS
SELECT
    id,
    email,
    name,
    created_at,
    updated_at,
    _kafka_offset,
    _kafka_topic,
    _kafka_partition,
    _kafka_timestamp
FROM users_kafka;

CREATE MATERIALIZED VIEW mv_prostheses TO prostheses_target AS
SELECT
    id,
    user_id,
    model,
    manufacture_date,
    created_at,
    updated_at,
    _kafka_offset,
    _kafka_topic,
    _kafka_partition,
    _kafka_timestamp
FROM prostheses_kafka;

CREATE MATERIALIZED VIEW mv_telemetry TO telemetry_target AS
SELECT
    prosthesis_id,
    timestamp,
    battery_level,
    _kafka_offset,
    _kafka_topic,
    _kafka_partition,
    _kafka_timestamp
FROM telemetry_kafka;

CREATE MATERIALIZED VIEW mv_user_prosthesis_reports
TO reports_db.user_prosthesis_reports AS
SELECT
    p.user_id,
    t.prosthesis_id,
    toDate(t.timestamp) AS report_date,
    count() AS usage_count,
    sum(1) * 5 AS total_usage_minutes,
    avg(t.battery_level) AS avg_battery_level,
    count() AS commands_executed,
    max(t.timestamp) AS last_activity,
    min(t.timestamp) AS data_period_start,
    max(t.timestamp) AS data_period_end
FROM telemetry_target t
JOIN prostheses_target p ON t.prosthesis_id = p.id
GROUP BY
    p.user_id,
    t.prosthesis_id,
    report_date;
