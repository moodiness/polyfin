-- Remembering versions is opt-in. Removing the setting, resetting
-- preferences or deleting the account also removes all its choices.
CREATE TABLE version_choice_users (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE
);

-- Addons may stop listing a file, or list it under a new URL. Keep
-- only its identifier, and only use it among the versions offered now.
CREATE TABLE version_choices (
    user_id uuid NOT NULL REFERENCES version_choice_users(user_id) ON DELETE CASCADE,
    item_id uuid NOT NULL,
    version_id uuid NOT NULL,
    PRIMARY KEY (user_id, item_id)
);
