-- +goose Up
-- The interface of 1.38 has one shell with a sidebar: black takes the place
-- of the oled theme and light that of soft, the layout is gone, and accent,
-- density, page width, sidebar, split view and single-key shortcuts are
-- preferences. The CHECKs of theme and layout keep the old values, so a
-- downgrade still works.
ALTER TABLE user_preferences DROP CONSTRAINT user_preferences_theme_check;
ALTER TABLE user_preferences ADD CONSTRAINT user_preferences_theme_check
    CHECK (theme IN ('system', 'light', 'dark', 'black', 'oled', 'soft'));
UPDATE user_preferences SET theme = CASE theme WHEN 'oled' THEN 'black' ELSE 'light' END, updated_at = now()
WHERE theme IN ('oled', 'soft');
UPDATE user_preferences SET layout = '' WHERE layout <> '';

ALTER TABLE user_preferences
    ADD COLUMN accent          text    NOT NULL DEFAULT 'blue'
        CHECK (accent IN ('blue', 'lilac', 'green', 'orange', 'pink')),
    ADD COLUMN density         text    NOT NULL DEFAULT 'comfortable' CHECK (density IN ('comfortable', 'compact')),
    ADD COLUMN width           text    NOT NULL DEFAULT 'centered' CHECK (width IN ('centered', 'full')),
    ADD COLUMN sidebar_nav     text    NOT NULL DEFAULT 'open' CHECK (sidebar_nav IN ('open', 'rail')),
    ADD COLUMN sidebar_reading text    NOT NULL DEFAULT 'auto' CHECK (sidebar_reading IN ('auto', 'open', 'rail')),
    ADD COLUMN split_view      boolean NOT NULL DEFAULT false,
    ADD COLUMN single_keys     boolean NOT NULL DEFAULT true;
