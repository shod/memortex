-- Step 1 of the example module: the notes table. Each note belongs to a card.
CREATE TABLE example_notes (
    id      INTEGER PRIMARY KEY,
    card_id INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
    text    TEXT NOT NULL
);
