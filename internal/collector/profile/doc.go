// Package profile turns the user's profile.md file into pinned "person"
// cards. It uses no LLM: the file content is parsed and stored as is, after
// redaction. The file format is described in
// specs/006-mcp-server/contracts/profile-file.md.
package profile
