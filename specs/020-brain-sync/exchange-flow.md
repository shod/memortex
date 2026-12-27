# Exchange flow (input for plan.md)

Draft diagram of the card exchange between two instances. Use it in `plan.md` and in the contracts.
Requirements: [spec.md](spec.md) FR-005…FR-019.

```mermaid
sequenceDiagram
    autonumber
    participant HD as home-pc daemon
    participant HF as sync_dir\home-pc\
    participant OD as OneDrive
    participant CF as sync_dir\cloudpc\
    participant CD as cloudpc daemon

    Note over HD,CD: Create a card
    HD->>HD: LLM makes a card<br/>uid = ULID, origin = home-pc
    HD->>HD: redact
    HD->>HF: export: writes own notes only
    HF->>OD: OneDrive uploads the file
    OD-->>CD: the file arrives on cloudpc
    CD->>HF: scheduled import: reads foreign folders
    CD->>CD: check the file<br/>partial file → warning, retry later
    CD->>CD: redact, project and namespace filter
    CD->>CD: new (origin, uid) → add the card<br/>entities by (kind, name), projects by slug
    CD->>CD: computes automatic links, no LLM

    Note over HD,CD: Repeated import
    CD->>HF: reads again
    CD->>CD: same hash → no change

    Note over HD,CD: Update a card
    HD->>HF: rewrites the note, same uid
    HF->>OD: sync
    CD->>HF: import
    CD->>CD: different hash → update the card

    Note over HD,CD: Delete a card
    HD->>HF: removes the note, writes a tombstone
    HF->>OD: sync
    CD->>HF: import finds the tombstone
    CD->>CD: removes the card and its links
    HD->>HF: after 30 days removes the tombstone

    Note over HD,CD: The same in the other direction
    CD->>CF: export of own cards
    CF->>OD: sync
    HD->>CF: import of cloudpc cards
```

Rules:

- Each daemon writes only to its own instance folder and reads only the other instance folders.
- OneDrive only copies files. The daemons never connect to each other.
- The import never changes or removes files in a foreign instance folder.
