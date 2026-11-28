-- One payment per order. Money is integer cents, copied from the order so a
-- webhook can be checked against what we expected to receive.
CREATE TABLE IF NOT EXISTS payments (
  id TEXT PRIMARY KEY,
  order_id TEXT NOT NULL UNIQUE,
  account_id TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT 'stripe',
  intent_id TEXT NOT NULL,
  amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
  currency CHAR(3) NOT NULL,
  status TEXT NOT NULL
    CHECK (status IN ('requires_payment', 'succeeded', 'failed', 'canceled', 'refunded')),
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS payments_intent_idx ON payments (intent_id);

-- Webhook events already handled. Stripe delivers at least once, so the same
-- event can arrive more than once.
CREATE TABLE IF NOT EXISTS webhook_events (
  event_id TEXT PRIMARY KEY,
  type TEXT NOT NULL,
  processed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
