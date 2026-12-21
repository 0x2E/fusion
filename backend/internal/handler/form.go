package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

const maxRequestFormBytes = 10 << 20

type requestFormStateKey struct{}

type requestFormState struct {
	err error
}

// parseRequestForm parses query and body parameters from both urlencoded and
// multipart/form-data bodies. Clients such as NewsFlash send multipart forms,
// which ParseForm alone ignores. Parsing happens before authentication, so the
// body and multipart memory are both capped at 10 MiB to bound unauthenticated
// work and keep file parts out of temp files. The result is cached on the gin
// context so middleware and handlers can both call it without re-wrapping.
func parseRequestForm(c *gin.Context) error {
	if state, ok := c.Get(requestFormStateKey{}); ok {
		return state.(*requestFormState).err
	}

	err := parseRequestFormOnce(c)
	c.Set(requestFormStateKey{}, &requestFormState{err: err})
	return err
}

func parseRequestFormOnce(c *gin.Context) error {
	r := c.Request
	if err := r.ParseForm(); err != nil {
		return err
	}
	if r.MultipartForm != nil {
		return nil
	}

	r.Body = http.MaxBytesReader(c.Writer, r.Body, maxRequestFormBytes)
	if err := r.ParseMultipartForm(maxRequestFormBytes); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return err
	}
	return nil
}
