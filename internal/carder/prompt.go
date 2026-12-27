package carder

import (
	_ "embed"
)

// PromptVersion is the version of the system prompt in prompt/system_v1.txt.
// Bump it together with a new prompt file.
const PromptVersion = 1

// SystemPrompt is the card generation system prompt. It is a copy of the
// text block in section 2 of docs/design/card-prompt.md.
//
//go:embed prompt/system_v1.txt
var SystemPrompt string

// CardSchema is the JSON schema of the model answer. It is a copy of
// docs/design/card.schema.json.
//
//go:embed schema/card.schema.json
var CardSchema []byte
