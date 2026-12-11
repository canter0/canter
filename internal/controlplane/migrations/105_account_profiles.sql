CREATE TABLE IF NOT EXISTS account_profiles (
 account_id text PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 nickname text NOT NULL DEFAULT '' CHECK (char_length(nickname) <= 64),
 username text UNIQUE CHECK (username IS NULL OR username ~ '^[a-z0-9][a-z0-9_]{2,31}$'),
 bio text NOT NULL DEFAULT '' CHECK (char_length(bio) <= 280),
 status text NOT NULL DEFAULT '' CHECK (char_length(status) <= 80),
 presence text NOT NULL DEFAULT 'online' CHECK (presence IN ('online','away','dnd','invisible')),
 avatar bytea,
 avatar_version text NOT NULL DEFAULT '',
 updated_at timestamptz NOT NULL DEFAULT now()
);
