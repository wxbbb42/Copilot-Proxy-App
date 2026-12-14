// Package responses holds the wire contract shared by Responses adapters.
package responses

// ModelAlias translates an upstream response back to the caller's model ID.
type ModelAlias struct{ From, To string }
