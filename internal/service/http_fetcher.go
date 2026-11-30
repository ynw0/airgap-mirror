package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/adapters/common"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

type HTTPFetcher struct{ Client *http.Client }

func (f HTTPFetcher) Open(ctx context.Context, r ports.FetchRequest) (ports.FetchResponse, error) {
	var o ports.FetchResponse
	c := f.Client
	if c == nil {
		c = common.NewHTTPClient()
	}
	// 与 Analyze 共用 User-Agent。部分国内镜像对 Go 默认 UA 的 GET 返回 403。
	q, e := common.NewRequest(ctx, http.MethodGet, r.URL)
	if e != nil {
		return o, e
	}
	if r.Offset > 0 {
		q.Header.Set("Range", fmt.Sprintf("bytes=%d-", r.Offset))
		if r.ETag != "" {
			q.Header.Set("If-Range", r.ETag)
		} else if r.LastModified != "" {
			q.Header.Set("If-Range", r.LastModified)
		}
	}
	x, e := c.Do(q)
	if e != nil {
		return o, e
	}
	if r.Offset > 0 && x.StatusCode != http.StatusPartialContent {
		body, _ := io.ReadAll(io.LimitReader(x.Body, 256))
		x.Body.Close()
		return o, fmt.Errorf("%s: upstream ignored range resume: http %d: %s", r.URL, x.StatusCode, strings.TrimSpace(string(body)))
	}
	o = ports.FetchResponse{Body: x.Body, StatusCode: x.StatusCode, ContentLength: x.ContentLength, ETag: x.Header.Get("ETag"), LastModified: x.Header.Get("Last-Modified"), AcceptRanges: strings.EqualFold(x.Header.Get("Accept-Ranges"), "bytes") || x.StatusCode == 206}
	if r.Offset > 0 {
		cr := x.Header.Get("Content-Range")
		if cr == "" || !strings.HasPrefix(cr, "bytes "+strconv.FormatInt(r.Offset, 10)+"-") {
			x.Body.Close()
			return ports.FetchResponse{}, fmt.Errorf("unexpected content-range %q", cr)
		}
		// Range responses must still identify the same entity as the checkpoint.
		if r.ETag != "" && x.Header.Get("ETag") != "" && x.Header.Get("ETag") != r.ETag {
			x.Body.Close()
			return ports.FetchResponse{}, fmt.Errorf("upstream etag changed during range resume")
		}
	}
	return o, nil
}
