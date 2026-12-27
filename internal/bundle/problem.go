package bundle

import "fmt"

// Problem is one error or warning found in a bundle file. File is the bare
// file name, Line and Column start at 1. Warning is false (the zero value)
// for an error and true for a warning; String does not show the difference.
//
// @created-by T009
// @modified-by T010, T003
type Problem struct {
	File    string
	Line    int
	Column  int
	Message string
	// Warning marks a problem that does not stop the load.
	//
	// @created-by T003
	Warning bool
}

// String formats the problem as "<file>:<line>:<column>: <message>".
//
// @created-by T009
// @modified-by T010
func (p Problem) String() string {
	return fmt.Sprintf("%s:%d:%d: %s", p.File, p.Line, p.Column, p.Message)
}
