package main

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/runtime-radar/go-plugin-flatbuf/tests"
	"github.com/stretchr/testify/assert"
)

func Test_main(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = exampleTransport{}
	t.Cleanup(func() { http.DefaultTransport = previous })
	got := tests.TestStdout(t, main)
	want := `Hello, go-plugin from 192.0.2.1`
	assert.Contains(t, got, want)
}

// Exercise the guest callback without contacting an external IP service.
type exampleTransport struct{}

func (exampleTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("192.0.2.1"))}, nil
}
