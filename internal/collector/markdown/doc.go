// Package markdown collects markdown and text files from configured folders.
//
// The collector walks the configured directories, selects files by the
// selection rules, reads their text, splits it into segments and passes the
// segments on for card building. Bad input and size limits are handled
// without stopping the run. The rules are described in
// specs/031-markdown-source/research.md (R5-R16).
//
// @created-by T002
package markdown
