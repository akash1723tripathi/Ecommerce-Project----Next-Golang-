-- Demo catalog so the store is never empty. Runs once, when the database is
-- first created. Photos are Unsplash placeholders; replace before launch.

INSERT INTO categories (slug, name) VALUES
  ('running', 'Running'),
  ('court', 'Court'),
  ('lifestyle', 'Lifestyle'),
  ('trail', 'Trail')
ON CONFLICT DO NOTHING;

INSERT INTO products (id, slug, name, description, color, category_slug, price_cents) VALUES
  ('prd_pace_runner', 'pace-runner', 'Pace Runner', 'A light daily trainer with a springy foam midsole for easy and tempo miles.', 'Chalk White', 'running', 11900),
  ('prd_tempo_flight', 'tempo-flight', 'Tempo Flight', 'Race-day speed with a carbon plate and a breathable knit upper.', 'Volt Yellow', 'running', 17900),
  ('prd_long_haul', 'long-haul', 'Long Haul', 'Max cushioning for long runs, with a wide, stable base.', 'Storm Grey', 'running', 14500),
  ('prd_baseline_low', 'baseline-low', 'Baseline Low', 'A clean leather court shoe with a cupsole that grips hard courts.', 'White Gum', 'court', 9500),
  ('prd_rally_mid', 'rally-mid', 'Rally Mid', 'Mid-top ankle support for basketball and pickup games.', 'Black Red', 'court', 12900),
  ('prd_city_loop', 'city-loop', 'City Loop', 'An everyday suede sneaker that pairs with everything.', 'Sand', 'lifestyle', 8900),
  ('prd_canvas_classic', 'canvas-classic', 'Canvas Classic', 'Simple vulcanised canvas, built to be worn in.', 'Navy', 'lifestyle', 6500),
  ('prd_ridge_trail', 'ridge-trail', 'Ridge Trail', 'Lugged outsole and a rock plate for technical trails.', 'Moss Green', 'trail', 15500)
ON CONFLICT DO NOTHING;

-- US sizes 7 to 12 in half steps, with uneven stock so some sizes sell out.
INSERT INTO product_variants (sku, product_id, size, stock)
SELECT upper(p.slug) || '-' || to_char(g.n / 2.0, 'FM99.0'), p.id, g.n / 2.0, (length(p.slug) * 7 + g.n * 3) % 12
FROM products p CROSS JOIN generate_series(14, 24) AS g(n)
ON CONFLICT DO NOTHING;

INSERT INTO product_images (product_id, position, url, alt)
SELECT p.id, 0,
  CASE WHEN row_number() OVER (ORDER BY p.id) % 2 = 0
    THEN 'https://images.unsplash.com/photo-1549298916-b41d501d3772?auto=format&fit=crop&w=1200&q=80'
    ELSE 'https://images.unsplash.com/photo-1460353581641-37baddab0fa2?auto=format&fit=crop&w=1200&q=80'
  END,
  p.name || ' in ' || p.color
FROM products p
ON CONFLICT DO NOTHING;
