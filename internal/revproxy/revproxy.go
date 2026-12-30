// Package revproxy sends a backend's answer on to whoever asked: what xbind's
// reverse proxies (a tile's API, a published site, a port of a tile sandbox)
// do alike about when that happens.
package revproxy

import (
	"net/http"
	"net/http/httputil"
	"time"

	"github.com/xbin-dev/xbin/internal/httpgz"
)

// short is the longest answer that is sent in one go: what the copy takes at a
// time (httputil's buffer).
const short = 32 << 10

// soon is how long the beginning of a short answer waits for its end. A
// variable for the tests.
var soon = 10 * time.Millisecond

// Serve answers r with what rp's backend answers; rp is made for this one
// request.
//
// An answer goes on piece by piece, each as it comes: an event stream, a
// model's words and a page sent in parts are with the reader when the backend
// sends them, and so is the header of one whose body takes its time. But that
// makes two writes of every answer, its header and its body, where nearly all
// are short and there at once. So one that declares its length, of at most
// 32 KiB, is sent when it is whole, or with what came of it after 10 ms: a
// backend that takes longer over a short answer has its beginning seen too.
//
// An answer that breaks off is cut off, after what came of it. Without a byte
// of an answer the closed connection would read as one the request never
// reached, and browsers send such a request again, a POST as well.
func Serve(rp *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) {
	underWay := false // an answer has begun and hasn't ended
	change := rp.ModifyResponse
	rp.FlushInterval = -1
	rp.ModifyResponse = func(res *http.Response) error {
		if change != nil {
			if err := change(res); err != nil {
				return err
			}
		}
		if n := res.ContentLength; n >= 0 && n <= short {
			rp.FlushInterval = soon // (an event stream goes on at once all the same: httputil sees to it)
		}
		underWay = true
		return nil
	}
	httpgz.Pass(w) // it goes on as the backend made it (D303)
	defer func() {
		if underWay { // it broke off: the panic that cuts the connection goes on after this
			_ = http.NewResponseController(w).Flush()
		}
	}()
	rp.ServeHTTP(w, r)
	underWay = false
}
