-- +goose Up
-- The Foglio and Corsie layouts are gone (1.37): their users go to the
-- Console. The CHECK of user_preferences keeps the old values, so a
-- downgrade still works.
UPDATE user_preferences SET layout = 'console', updated_at = now() WHERE layout IN ('foglio', 'corsie');
DELETE FROM instance_settings WHERE key = 'ui.default_layout';
