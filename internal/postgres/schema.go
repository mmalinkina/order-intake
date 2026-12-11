package postgres

const schema = `CREATE TABLE IF NOT EXISTS orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    digest bytea NOT NULL UNIQUE CHECK (octet_length(digest) = 32),
    filename text NOT NULL,
    pdf bytea NOT NULL,
    status text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'processing', 'ready', 'approved', 'failed')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    created_at timestamptz NOT NULL DEFAULT now(),
    run_after timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    lines jsonb,
    approved_lines jsonb,
    approved_at timestamptz,
    last_error text NOT NULL DEFAULT '',
    CHECK ((status = 'processing') = (lease_until IS NOT NULL)),
    CHECK ((status IN ('ready', 'approved')) = (lines IS NOT NULL)),
    CHECK ((status = 'approved') = (approved_lines IS NOT NULL AND approved_at IS NOT NULL))
);

ALTER TABLE orders
    ADD COLUMN IF NOT EXISTS model_reserved_micros bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS model_reserved_attempt integer NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS orders_queue_idx ON orders (run_after, id) WHERE status = 'queued';
CREATE INDEX IF NOT EXISTS orders_lease_idx ON orders (lease_until) WHERE status = 'processing';
`
