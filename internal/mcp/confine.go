package mcp

import "github.com/cpars-innovation/cpicli/pkg/atomicfile"

// ConfineWrites keeps the file rewrites of the tools (layout, lint fixes,
// normalisation) inside root: a link in it cannot lead a write outside.
// cpictl mcp and the tests call it the same way; undo lifts it.
func ConfineWrites(root string) (undo func(), err error) {
	if err := atomicfile.Confine(root); err != nil {
		return nil, err
	}
	return func() { _ = atomicfile.Confine("") }, nil
}
