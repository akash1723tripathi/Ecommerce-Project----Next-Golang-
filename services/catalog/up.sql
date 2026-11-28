-- Catalog schema: sneakers with sizes (variants), images and categories.
-- Prices are integer cents to avoid floating-point rounding on money.

CREATE TABLE IF NOT EXISTS categories (
  slug TEXT PRIMARY KEY CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS products (
  id TEXT PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  color TEXT NOT NULL DEFAULT '',
  category_slug TEXT NOT NULL REFERENCES categories(slug),
  price_cents BIGINT NOT NULL CHECK (price_cents > 0),
  currency CHAR(3) NOT NULL DEFAULT 'USD',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Full-text search over name (weighted higher), color and description.
  search TSVECTOR GENERATED ALWAYS AS (
    setweight(to_tsvector('english', name), 'A') ||
    setweight(to_tsvector('english', color), 'B') ||
    setweight(to_tsvector('english', description), 'C')
  ) STORED
);
CREATE INDEX IF NOT EXISTS products_search_idx ON products USING GIN (search);
CREATE INDEX IF NOT EXISTS products_category_created_idx ON products (category_slug, created_at DESC);
CREATE INDEX IF NOT EXISTS products_created_idx ON products (created_at DESC);

-- One row per size. Stock lives here so each size can sell out on its own.
CREATE TABLE IF NOT EXISTS product_variants (
  sku TEXT PRIMARY KEY,
  product_id TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  size NUMERIC(3,1) NOT NULL CHECK (size > 0),
  stock INTEGER NOT NULL DEFAULT 0 CHECK (stock >= 0),
  UNIQUE (product_id, size)
);

CREATE TABLE IF NOT EXISTS product_images (
  product_id TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  position SMALLINT NOT NULL CHECK (position >= 0),
  url TEXT NOT NULL,
  alt TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (product_id, position)
);

-- Stock held for an order. Keyed by order ID so a retried request never takes
-- stock twice; it also keeps the price the order was charged.
CREATE TABLE IF NOT EXISTS stock_reservations (
  order_id TEXT NOT NULL,
  sku TEXT NOT NULL REFERENCES product_variants(sku),
  product_id TEXT NOT NULL,
  name TEXT NOT NULL,
  size NUMERIC(3,1) NOT NULL,
  unit_price_cents BIGINT NOT NULL,
  currency CHAR(3) NOT NULL,
  quantity INTEGER NOT NULL CHECK (quantity > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  released_at TIMESTAMPTZ,
  PRIMARY KEY (order_id, sku)
);
