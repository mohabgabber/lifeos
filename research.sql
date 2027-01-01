-- Documents and term dictionaries are encrypted. The GIN index sees keyed
-- lexemes for one member. Source IDs in the archive are never global IDs.
CREATE TABLE IF NOT EXISTS research_index (
 app text NOT NULL DEFAULT 'research' CHECK(app='research'),
 owner text NOT NULL,
 batch text NOT NULL,
 item text NOT NULL,
 terms tsvector NOT NULL,
 payload bytea NOT NULL,
 PRIMARY KEY(owner,batch,item),
 FOREIGN KEY(app,owner,batch) REFERENCES lifeos_item(app,owner,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS research_terms ON research_index USING gin(terms);
