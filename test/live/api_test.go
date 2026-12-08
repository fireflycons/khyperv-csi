//go:build windows && live

package live

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	"google.golang.org/grpc/codes"
	"k8s.io/apimachinery/pkg/util/rand"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// noKey marks a request sent without the X-Api-Key header.
const noKey = "\x00"

// call sends a raw request to the service, so that specs see the status the
// REST client would hide. key is the API key to send: "" for the real one,
// noKey for none.
func call(ctx context.Context, method, path, key string) (status int, body string) {
	req, err := http.NewRequestWithContext(ctx, method, env.serviceURL+path, http.NoBody)
	Expect(err).NotTo(HaveOccurred())

	switch key {
	case "":
		req.Header.Set("X-Api-Key", env.apiKey)
	case noKey:
	default:
		req.Header.Set("X-Api-Key", key)
	}

	resp, err := env.httpClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()

	b, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, string(b)
}

// apiSpecs is test 2: API security.
func apiSpecs() {
	Describe("2 API security", Label("API"), func() {

		It("refuses a request without the key or with a wrong one", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodGet, "/volumes", noKey)
			Expect(status).To(Equal(http.StatusForbidden), fmtErr(status, body))

			status, body = call(ctx, http.MethodGet, "/volumes", uuid.NewString())
			Expect(status).To(Equal(http.StatusForbidden), fmtErr(status, body))
		})

		It("answers a request with the key", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodGet, "/volumes", "")
			Expect(status).To(Equal(http.StatusOK), fmtErr(status, body))

			var list map[string]json.RawMessage
			Expect(json.Unmarshal([]byte(body), &list)).To(Succeed())
			Expect(list).To(HaveKey("volumes"))
		})

		It("refuses a PowerShell injection in a volume name, which has no effect", func(ctx SpecContext) {
			marker := env.pvStore + `\` + env.ns + "-pwned"
			name := "$(New-Item " + marker + ")"

			status, body := call(ctx, http.MethodPost, "/volume/"+url.PathEscape(name)+"/size/1", "")
			Expect(status).To(Equal(http.StatusBadRequest), fmtErr(status, body))

			exists, err := hostOne[bool](env.host, `Test-Path -LiteralPath $a.Path`, map[string]string{"Path": marker})
			Expect(err).NotTo(HaveOccurred())
			Expect(exists).To(BeFalse(), "the injected command ran: %s exists", marker)
		})

		DescribeTable("refuses a bad name or ID",
			func(ctx SpecContext, method, path string) {
				status, body := call(ctx, method, path, "")
				Expect(status).To(Equal(http.StatusBadRequest), fmtErr(status, body))
			},
			Entry("a quote in a volume name", http.MethodPost, "/volume/"+url.PathEscape("a'b")+"/size/1"),
			Entry("a backtick in a volume name", http.MethodPost, "/volume/"+url.PathEscape("a`b")+"/size/1"),
			Entry("a volume ID that isn't a UUID", http.MethodDelete, "/volume/not-a-uuid"),
			Entry("a node ID that isn't a UUID", http.MethodPut, "/attachment/not-a-uuid/volume/"+uuid.NewString()),
			Entry("a volume ID that isn't a UUID, to attach", http.MethodPut, "/attachment/"+uuid.NewString()+"/volume/not-a-uuid"),
		)

		It("refuses an unknown vhdType", func(ctx SpecContext) {
			name := env.ns + "-" + rand.String(5)
			status, body := call(ctx, http.MethodPost, "/volume/"+name+"/size/1073741824?vhdType=bogus", "")
			Expect(status).To(Equal(http.StatusBadRequest), fmtErr(status, body))
		})

		It("serves the health check and Swagger UI without a key", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodGet, "/healthz", noKey)
			Expect(status).To(Equal(http.StatusOK), fmtErr(status, body))

			status, body = call(ctx, http.MethodGet, "/", noKey)
			Expect(status).To(Equal(http.StatusOK), fmtErr(status, body))
		})

		It("reports an out-of-range nexttoken as ABORTED in the body", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodGet, "/volumes?nexttoken=999999", "")
			Expect(status).To(Equal(http.StatusInternalServerError), fmtErr(status, body))

			var e rest.Error
			Expect(json.Unmarshal([]byte(body), &e)).To(Succeed())
			Expect(e.Code).To(Equal(codes.Aborted), body)
		})
	})
}
