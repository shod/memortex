// Package apiproto holds the JSON wire types of the local API.
//
// The server (internal/api) and the clients (pkg/apiclient) share these
// types. The package is a leaf: it must not import other project packages.
//
// The package is public and stable. A breaking change to a type or a JSON
// field needs a new major version of the package (FR-019b).
package apiproto
