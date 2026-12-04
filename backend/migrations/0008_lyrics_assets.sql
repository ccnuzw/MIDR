ALTER TABLE media_assets DROP CONSTRAINT media_assets_mime_check;
ALTER TABLE media_assets
    ADD CONSTRAINT media_assets_mime_check CHECK (mime IN ('image/png', 'image/jpeg', 'audio/mpeg', 'video/mp4', 'text/plain'));
