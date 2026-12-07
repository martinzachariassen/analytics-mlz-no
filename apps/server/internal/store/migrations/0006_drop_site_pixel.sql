-- The tracking pixel (GET /api/pixel.gif) was removed, so its per-site setting goes too.
ALTER TABLE sites DROP COLUMN pixel_enabled;
