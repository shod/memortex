package example

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/pkg/apiproto"
)

// scopeDescription is the sentence about the scope argument.
const scopeDescription = "Optional scope: personal, team or all; the client profile can narrow it."

// countSchema is the input schema of example_count.
const countSchema = `{"type":"object","properties":{"scope":{"type":"string","description":"personal, team or all"}}}`

// addSchema is the input schema of example_add.
const addSchema = `{"type":"object","required":["card_id","text"],"properties":{` +
	`"card_id":{"type":"integer","description":"id of the card"},` +
	`"text":{"type":"string","description":"text of the note, 1-2000 characters"}}}`

// maxNoteText is the longest note text.
const maxNoteText = 2000

// noteRequest is the body of POST /example/notes.
type noteRequest struct {
	CardID int64  `json:"card_id"`
	Text   string `json:"text"`
}

// noteAnswer is the answer of POST /example/notes.
type noteAnswer struct {
	ID int64 `json:"id"`
}

// countTool answers the number of notes in a scope. It reads the read-only database.
//
// @created-by T020
func countTool(ctx context.Context, c ext.ToolContext, args json.RawMessage) (ext.ToolResult, error) {
	var in struct {
		Scope string `json:"scope"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return ext.ToolResult{Text: "invalid arguments", IsError: true}, nil
		}
	}
	dec, err := c.ResolveScope(ctx, in.Scope)
	if err != nil {
		return ext.ToolResult{}, err
	}
	query, qargs := `SELECT COUNT(*) FROM example_notes`, []any{}
	if dec.Scope != "all" {
		query = `SELECT COUNT(*) FROM example_notes n JOIN ext_cards c ON c.id = n.card_id WHERE c.scope = ?`
		qargs = append(qargs, dec.Scope)
	}
	var n int
	err = c.Read(ctx, func(q ext.Queryer) error {
		return q.QueryRowContext(ctx, query, qargs...).Scan(&n)
	})
	if err != nil {
		return ext.ToolResult{}, &ext.SafeError{Text: "could not count the notes", Err: err}
	}
	out, err := json.Marshal(map[string]any{"count": n, "scope": dec.Scope})
	if err != nil {
		return ext.ToolResult{}, err
	}
	return ext.ToolResult{Text: string(out)}, nil
}

// addTool adds a note through the route of the module: the tool process has no write access.
//
// @created-by T020
func addTool(ctx context.Context, c ext.ToolContext, args json.RawMessage) (ext.ToolResult, error) {
	var in noteRequest
	if err := json.Unmarshal(args, &in); err != nil || in.CardID < 1 || in.Text == "" {
		return ext.ToolResult{Text: "card_id and text are required", IsError: true}, nil
	}
	var out noteAnswer
	err := c.Daemon().Do(ctx, http.MethodPost, "/example/notes", nil, in, &out)
	var ae *apiproto.APIError
	switch {
	case errors.As(err, &ae):
		return ext.ToolResult{Text: "the daemon refused the note: " + ae.Code, IsError: true}, nil
	case err != nil:
		return ext.ToolResult{Text: "the daemon does not run; start it: memortex run", IsError: true}, nil
	}
	return ext.ToolResult{Text: fmt.Sprintf("note %d added", out.ID)}, nil
}

// addNote handles POST /example/notes: it stores one note of a card.
//
// @created-by T020
func (m *module) addNote(w http.ResponseWriter, r *http.Request) {
	ref := m.daemon.Load()
	if ref == nil {
		ext.WriteError(w, http.StatusServiceUnavailable, apiproto.CodeNotReady, "the module is not ready")
		return
	}
	var in noteRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.CardID < 1 || in.Text == "" || len(in.Text) > maxNoteText {
		ext.WriteError(w, http.StatusBadRequest, apiproto.CodeBadRequest, "card_id and text are required")
		return
	}
	var id int64
	ctx := r.Context()
	err := ref.d.Write(ctx, func(tx ext.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO example_notes (card_id, text) VALUES (?, ?)`, in.CardID, in.Text)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		ext.WriteError(w, http.StatusNotFound, apiproto.CodeNotFound, "the card does not exist")
		return
	}
	ref.d.Publish(addedEvent, noteAdded{ID: id, CardID: in.CardID})
	ext.WriteJSON(w, http.StatusOK, noteAnswer{ID: id})
}

// addedEvent is the event that the write route publishes after it stores a note.
//
// @created-by T025
const addedEvent = "example.added"

// noteAdded is the data of the added event. It holds ids only, not the text of the note.
//
// @created-by T025
type noteAdded struct {
	ID     int64 `json:"id"`
	CardID int64 `json:"card_id"`
}

// noteItem is one note in the answer of GET /example/notes.
type noteItem struct {
	ID     int64  `json:"id"`
	CardID int64  `json:"card_id"`
	Text   string `json:"text"`
}

// notesAnswer is the answer of GET /example/notes.
type notesAnswer struct {
	Notes []noteItem `json:"notes"`
}

// listNotes handles GET /example/notes: it lists the notes, the newest first.
//
// @created-by T021
func (m *module) listNotes(w http.ResponseWriter, r *http.Request) {
	ref := m.daemon.Load()
	if ref == nil {
		ext.WriteError(w, http.StatusServiceUnavailable, apiproto.CodeNotReady, "the module is not ready")
		return
	}
	out := notesAnswer{Notes: []noteItem{}}
	ctx := r.Context()
	err := ref.d.Read(ctx, func(q ext.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT id, card_id, text FROM example_notes ORDER BY id DESC LIMIT 100`)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var n noteItem
			if err := rows.Scan(&n.ID, &n.CardID, &n.Text); err != nil {
				return err
			}
			out.Notes = append(out.Notes, n)
		}
		return rows.Err()
	})
	if err != nil {
		ext.WriteError(w, http.StatusInternalServerError, apiproto.CodeInternal, "could not read the notes")
		return
	}
	ext.WriteJSON(w, http.StatusOK, out)
}
