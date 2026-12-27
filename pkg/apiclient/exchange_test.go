package apiclient

import (
	"errors"
	"net/http"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T054
// @spec FR-020
func TestExchangeDecodesResult(t *testing.T) {
	tok := testToken(54)
	api := newControlAPI(t, http.StatusOK,
		`{"export":{"written":3,"updated":1,"removed":0,"tombstones":1},`+
			`"import":{"imported":50,"updated":2,"deleted":1,"unchanged":940,"skipped":4,"failed":1},`+
			`"duration_ms":1800,"warnings":[{"folder":"f","path":"p.md","kind":"partial","message":"m"}]}`)

	got, err := api.client(tok).Exchange(t.Context())
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	api.check(t, tok, http.MethodPost, "/exchange", "", false)
	if got.Export.Written != 3 || got.Export.Tombstones != 1 || got.Import.Imported != 50 ||
		got.Import.Failed != 1 || got.DurationMS != 1800 || len(got.Warnings) != 1 || got.Warnings[0].Kind != "partial" {
		t.Errorf("result = %+v", got)
	}
}

// @created-by T054
// @spec FR-020
func TestExchangeErrorCodes(t *testing.T) {
	for _, code := range []string{apiproto.CodeExchangeOff, apiproto.CodeBusy} {
		t.Run(code, func(t *testing.T) {
			api := newControlAPI(t, http.StatusConflict, `{"error":{"code":"`+code+`","message":"x"}}`)

			_, err := api.client(testToken(54)).Exchange(t.Context())
			var apiErr *apiproto.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != code {
				t.Fatalf("err = %v, want api error %s", err, code)
			}
		})
	}
}
