CREATE TABLE initiative_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    initiative_id uuid NOT NULL REFERENCES initiatives(id),
    version_id uuid REFERENCES file_versions(id),
    author_id text NOT NULL,
    body text NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX initiative_messages_initiative_idx ON initiative_messages(initiative_id, created_at, id);
