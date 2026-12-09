package ops

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseScriptDoc(t *testing.T) {
	src := `/*
 * Header helpers for monitoring. Shared by all order flows.
 */
import com.sap.gateway.ip.core.customdev.util.Message

/**
 * Sets the order number as a custom header. Reads header OrderNo.
 *
 * Call: script collection Orders_Scripts, Headers.groovy, function setOrderHeader.
 * @param message the message
 */
def Message setOrderHeader(Message message) {
    if (message) {
        return message
    }
}

// Removes technical headers
// before the receiver call.
Message cleanHeaders(Message message) {
    message
}

def undocumented(String a, int b) {
}

@Deprecated
private static String helper(x) {
    return x
}

class Inner {
    def method() {}
}
`
	d := ParseScriptDoc([]byte(src))
	assert.Equal(t, "Header helpers for monitoring. Shared by all order flows.", d.Header)
	assert.Equal(t, "Header helpers for monitoring.", d.Summary)
	require.Len(t, d.Functions, 4)
	f := d.Functions[0]
	assert.Equal(t, "setOrderHeader", f.Name)
	assert.Equal(t, "Message message", f.Params)
	assert.Equal(t, 12, f.Line)
	assert.Equal(t, "Sets the order number as a custom header.", f.Summary)
	assert.Contains(t, f.Doc, "Call: script collection Orders_Scripts")
	assert.Equal(t, "Removes technical headers before the receiver call.", d.Functions[1].Summary)
	assert.Equal(t, "undocumented", d.Functions[2].Name)
	assert.False(t, d.Functions[2].Documented())
	assert.Equal(t, "helper", d.Functions[3].Name)
	assert.True(t, d.Functions[3].Private)

	// the comment directly above the only function is its doc, not a file header
	d = ParseScriptDoc([]byte("/** Maps the body. */\ndef Message processData(Message message) {\n}\n"))
	assert.Empty(t, d.Header)
	assert.Equal(t, "Maps the body.", d.Summary)
	assert.Equal(t, "Maps the body.", d.Functions[0].Summary)

	// top-level calls and statements are no declarations
	d = ParseScriptDoc([]byte("def x = foo(1)\nif (x) {\n}\nreturn bar(x) {\n}\n"))
	assert.Empty(t, d.Functions)
}

func TestScriptHeaderBeforeImports(t *testing.T) {
	d := ParseScriptDoc([]byte("// Logs the order number.\nimport x.Message\ndef Message processData(Message message) {\n}\n"))
	assert.Equal(t, "Logs the order number.", d.Header)
	assert.False(t, d.Functions[0].Documented(), "an import separates the header from the function")
}

// The doc comment after the imports is the file's header (#103).
func TestScriptHeaderAfterImports(t *testing.T) {
	src := `package com.example

import com.sap.gateway.ip.core.customdev.util.Message
import groovy.json.JsonBuilder
import groovy.transform.Field

/**
 * Maps the source rows to the outbound message, normalised to quarter-hour granularity.
 */
@Field final LocalDate CUTOFF = LocalDate.of(2020, 1, 1)
def Message processData(Message message) {
}
`
	d := ParseScriptDoc([]byte(src))
	assert.Contains(t, d.Header, "granularity")
	assert.Equal(t, "Maps the source rows to the outbound message, normalised to quarter-hour granularity.", d.Summary)
	assert.False(t, d.Functions[0].Documented(), "the field separates the header from the function")

	// right above the function after the imports: the function's, as before
	d = ParseScriptDoc([]byte("import x.Message\n\n/** Maps the body. */\ndef Message processData(Message message) {\n}\n"))
	assert.Empty(t, d.Header)
	assert.Equal(t, "Maps the body.", d.Functions[0].Summary)

	// a statement before the comment: no header
	d = ParseScriptDoc([]byte("import x.Message\ndef x = 1\n/** Not the header. */\n"))
	assert.Empty(t, d.Header)

	// JavaScript: imports over several lines and "use strict"
	js := "'use strict';\nimport {\n  a,\n  b\n} from './x.js';\nimport c from 'c';\n\n// Converts the payload to CSV.\nfunction main() {}\n"
	assert.Equal(t, "Converts the payload to CSV.", leadingComment(strings.Split(js, "\n"), false))
}

// A comment between imports labels them, not the file; annotations may nest
// parentheses (follow-ups of the #103 review).
func TestScriptHeaderImportGroupsAndAnnotations(t *testing.T) {
	src := "import a.Message\n// JSON helpers\nimport groovy.json.JsonSlurper\n\n/** Splits orders by region. */\n@Field final int X = 1\ndef Message processData(Message m) {\n}\n"
	d := ParseScriptDoc([]byte(src))
	assert.Equal(t, "Splits orders by region.", d.Header)

	// only a group comment and then code: no header
	d = ParseScriptDoc([]byte("import a.Message\n// JSON helpers\nimport b.X\ndef x = 1\n"))
	assert.Empty(t, d.Header)

	// a comment at the very top stays the header even before the imports
	d = ParseScriptDoc([]byte("// Routes orders.\nimport a.Message\n// helpers\nimport b.X\n"))
	assert.Equal(t, "Routes orders.", d.Header)

	for line, want := range map[string]bool{
		"@CompileStatic":                                true,
		`@SuppressWarnings("unchecked")`:                true,
		`@Foo(bar = @Baz(1), s = "a)b") @CompileStatic`: true,
		"@groovy.transform.Field":                       true,
		"@Field final X = 1":                            false,
		"@Foo(x":                                        false,
		"def x = 1":                                     false,
	} {
		assert.Equal(t, want, annotationOnly(line), line)
	}

	// a nested annotation above a function: the comment stays the function's
	d = ParseScriptDoc([]byte("/** Maps the body. */\n@Foo(bar = @Baz(1))\ndef Message processData(Message message) {\n}\n"))
	assert.Empty(t, d.Header)
	assert.Equal(t, "Maps the body.", d.Functions[0].Summary)
}
