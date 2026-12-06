CREATE TABLE dialogue_session (
    id TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    title TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    snapshot TEXT NOT NULL
);

CREATE INDEX dialogue_session_recent ON dialogue_session(owner, updated_at DESC, id);
CREATE UNIQUE INDEX dialogue_session_empty ON dialogue_session(owner) WHERE title = '';

CREATE TABLE dialogue_opportunity (
    opportunity_id INTEGER NOT NULL REFERENCES opportunity(id),
    session_id TEXT NOT NULL REFERENCES dialogue_session(id),
    original INTEGER NOT NULL,
    PRIMARY KEY (opportunity_id, session_id)
);

CREATE UNIQUE INDEX dialogue_opportunity_origin ON dialogue_opportunity(opportunity_id) WHERE original = 1;
