package api

import (
	"io"
	"log"
	"net/http"
	"runtime"
	"strings"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// logRequests writes a line for each request.
func logRequests(to io.Writer) func(http.Handler) http.Handler {
	return chimiddleware.RequestLogger(requestLog{&chimiddleware.DefaultLogFormatter{
		Logger: log.New(to, "", log.LstdFlags), NoColor: runtime.GOOS == "windows",
	}})
}

type requestLog struct{ lines chimiddleware.LogFormatter }

// NewLogEntry leaves out the query: it can have the private text that the user searches for.
func (l requestLog) NewLogEntry(r *http.Request) chimiddleware.LogEntry {
	shown := *r
	shown.RequestURI, _, _ = strings.Cut(r.RequestURI, "?")
	return l.lines.NewLogEntry(&shown)
}
