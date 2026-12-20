package plugin

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

// A failing call leaves the JavaScript stack in the log, so a failure in the
// field says which line of the plugin threw; the error the listener sees
// stays the plugin's message.
func TestFailedCallLogsTheStack(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	p := load(t, plain, `
export function show({ id }) {
  return inner(id);
}
function inner(id) {
  const books = undefined;
  return books[id];
}
`)
	err := p.call("show", map[string]any{"id": "42"}, nil)
	if err == nil {
		t.Fatal("the call answered")
	}
	if !strings.Contains(err.Error(), "reading '42'") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), "at inner") {
		t.Fatalf("the error carries the stack: %v", err)
	}
	text := logs.String()
	if !strings.Contains(text, "at inner") || !strings.Contains(text, "index.js") {
		t.Fatalf("log = %q", text)
	}
}
