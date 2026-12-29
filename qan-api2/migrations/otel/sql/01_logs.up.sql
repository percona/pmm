CREATE TABLE IF NOT EXISTS logs (
    `Timestamp` DateTime64(9) CODEC(Delta(8), ZSTD(3)),
    `TimestampTime` DateTime DEFAULT toDateTime(Timestamp),
    `TraceId` String CODEC(ZSTD(3)),
    `SpanId` String CODEC(ZSTD(3)),
    `TraceFlags` UInt8,
    `SeverityText` LowCardinality(String) CODEC(ZSTD(3)),
    `SeverityNumber` UInt8,
    `ServiceName` LowCardinality(String) CODEC(ZSTD(3)),
    `Body` String CODEC(ZSTD(3)),
    `ResourceSchemaUrl` LowCardinality(String) CODEC(ZSTD(3)),
    `ResourceAttributes` Map(LowCardinality(String), String) CODEC(ZSTD(3)),
    `ScopeSchemaUrl` LowCardinality(String) CODEC(ZSTD(3)),
    `ScopeName` String CODEC(ZSTD(3)),
    `ScopeVersion` LowCardinality(String) CODEC(ZSTD(3)),
    `ScopeAttributes` Map(LowCardinality(String), String) CODEC(ZSTD(3)),
    `LogAttributes` Map(LowCardinality(String), String) CODEC(ZSTD(3)),
    `EventName` String CODEC(ZSTD(3)),
    `PmmNodeId` LowCardinality(String) MATERIALIZED ResourceAttributes['pmm.node_id'],
    `PmmServiceId` LowCardinality(String) MATERIALIZED ResourceAttributes['pmm.service_id'],
    `PmmLogSourceId` LowCardinality(String) MATERIALIZED ResourceAttributes['pmm.log_source_id'],
    `RecordNumber` UInt64 MATERIALIZED toUInt64OrZero(LogAttributes['log.file.record_number']) CODEC(Delta(8), ZSTD(1)),
    `EventId` UInt64 DEFAULT rand64(),
    `PatternHash` UInt64 MATERIALIZED cityHash64(substringUTF8(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(substringUTF8(Body, 1, 1024), '\\bmsg="((?\x3A[^"\\\\]|\\\\.)*)"', 'msg=\\1'), '\\bmsg=\\\\"((?\x3A[^"\\\\]|\\\\[^"])*)\\\\"', 'msg=\\1'), '((?\x3A^|\\W)(?\x3A[BENXbenx]|_\\w+)?)(?\x3A\'[^\']*\'|"[^"]*")+|"[^"]*"', '\\1\'?\''), '\\b[0-9]{4}[-/.][0-9]{2}[-/.][0-9]{2}[T ][0-9]{2}\x3A[0-9]{2}(\x3A[0-9]{2}(\\.[0-9]+)?)?(Z|[+-][0-9]{2}\x3A?[0-9]{2})?', '?'), '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}', '?'), '\\b[0-9a-fA-F]{8,}\\b', '?'), '\\b[0-9]{1,3}(\\.[0-9]{1,3}){3}\\b', '?'), '\\b[0-9]+(_[0-9]+)+\\b', '?'), '\\b[0-9]+(\\.[0-9]+)?[a-zA-Z]{1,3}\\b', '?'), '\\b[0-9]+(\\.[0-9]+)?\\b', '?'), '\'\\?\'(\\s*,\\s*\'\\?\')+', '\'?\''), '\\?(\\s*,\\s*\\?)+', '?'), 1, 200)) CODEC(ZSTD(1)),
    `SearchAttributes` String MATERIALIZED lowerUTF8(arrayStringConcat(arrayConcat(
        mapValues(mapFilter((k, v) -> NOT (startsWith(k, 'log.file.') OR startsWith(k, 'pmm.')), LogAttributes)),
        mapValues(mapFilter((k, v) -> NOT (startsWith(k, 'pmm.') OR k = 'service.name'), ResourceAttributes))), '\n')) CODEC(ZSTD(1)),
    INDEX idx_trace_id TraceId TYPE bloom_filter(0.001) GRANULARITY 1,
    INDEX idx_body lowerUTF8(Body) TYPE ngrambf_v1(4, 65536, 2, 0) GRANULARITY 16,
    INDEX idx_attributes SearchAttributes TYPE ngrambf_v1(4, 65536, 2, 0) GRANULARITY 16
) ENGINE = {{ .engine }}
PARTITION BY toDate(TimestampTime)
ORDER BY (PmmNodeId, PmmServiceId, ServiceName, TimestampTime)
SETTINGS index_granularity = 2048, ttl_only_drop_parts = 1;
