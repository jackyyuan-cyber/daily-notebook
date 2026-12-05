// A stand-in for a COS bucket, for testing the iOS client without real
// credentials. It checks every request's signature with the official SDK's
// own signing code, and answers in COS's XML. With -selftest it first drives
// itself through the SDK's client (the calls the Mac app's cloud.go makes),
// which shows the stand-in speaks the protocol that client expects.
package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"flag"
	"fmt"
	"hash/crc64"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	cos "github.com/tencentyun/cos-go-sdk-v5"
)

const (
	secretID  = "AKIDfakefakefakefake"
	secretKey = "fakeSecretKey0123456789"
)

type bucket struct {
	mu    sync.Mutex
	objs  map[string][]byte
	page  int
	pages int
	seen  []string
}

func xmlError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<?xml version='1.0' encoding='utf-8' ?>\n<Error><Code>%s</Code><Message>%s</Message><Resource>r</Resource><RequestId>id</RequestId></Error>", code, msg)
}

// signed reports whether the request carries the Authorization the SDK would
// compute for it with our secret.
func signed(r *http.Request) (string, string) {
	got := r.Header.Get("Authorization")
	fields := map[string]string{}
	for _, kv := range strings.Split(got, "&") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			fields[k] = v
		}
	}
	if fields["q-ak"] != secretID {
		return "InvalidAccessKeyId", "The access key Id you provided does not exist in our records."
	}
	var times [2]int64
	for i, s := range strings.SplitN(fields["q-sign-time"], ";", 2) {
		times[i], _ = strconv.ParseInt(s, 10, 64)
	}
	if now := time.Now().Unix(); now < times[0] || now > times[1] {
		return "AccessDenied", "Request has expired"
	}
	clone, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), nil)
	for _, h := range strings.Split(fields["q-header-list"], ";") {
		switch h {
		case "", "host":
		case "content-length":
			clone.Header.Set(h, strconv.FormatInt(r.ContentLength, 10))
		default:
			clone.Header.Set(h, r.Header.Get(h))
		}
	}
	at := &cos.AuthTime{SignStartTime: time.Unix(times[0], 0), SignEndTime: time.Unix(times[1], 0), KeyStartTime: time.Unix(times[0], 0), KeyEndTime: time.Unix(times[1], 0)}
	cos.AddAuthorizationHeader(secretID, secretKey, "", clone, at)
	if want := clone.Header.Get("Authorization"); want != got {
		return "SignatureDoesNotMatch", "The Signature you specified is invalid."
	}
	return "", ""
}

type contents struct {
	Key          string
	LastModified string
	ETag         string
	Size         int
	StorageClass string
}

type listResult struct {
	XMLName     xml.Name `xml:"ListBucketResult"`
	Name        string
	Prefix      string
	Marker      string
	MaxKeys     int
	IsTruncated bool
	NextMarker  string `xml:",omitempty"`
	Contents    []contents
}

func etagOf(b []byte) string {
	sum := md5.Sum(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func (b *bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if code, msg := signed(r); code != "" {
		xmlError(w, http.StatusForbidden, code, msg)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/")
	b.seen = append(b.seen, r.Method+" "+r.URL.EscapedPath())
	switch {
	case r.Method == http.MethodGet && key == "":
		q := r.URL.Query()
		var keys []string
		for k := range b.objs {
			if strings.HasPrefix(k, q.Get("prefix")) && k > q.Get("marker") {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		max, _ := strconv.Atoi(q.Get("max-keys"))
		if max <= 0 || max > b.page {
			max = b.page
		}
		res := listResult{Name: "fake-1250000000", Prefix: q.Get("prefix"), Marker: q.Get("marker"), MaxKeys: max}
		if len(keys) > max {
			keys, res.IsTruncated = keys[:max], true
			// Every other page leaves NextMarker out: clients fall back to the last key.
			if b.pages++; b.pages%2 == 1 {
				res.NextMarker = keys[len(keys)-1]
			}
		}
		for _, k := range keys {
			res.Contents = append(res.Contents, contents{Key: k, LastModified: "2026-12-05T00:00:00.000Z", ETag: etagOf(b.objs[k]), Size: len(b.objs[k]), StorageClass: "STANDARD"})
		}
		w.Header().Set("Content-Type", "application/xml")
		out, _ := xml.Marshal(res)
		w.Write([]byte("<?xml version='1.0' encoding='utf-8' ?>\n"))
		w.Write(out)
	case r.Method == http.MethodGet:
		data, ok := b.objs[key]
		if !ok {
			xmlError(w, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.")
			return
		}
		w.Header().Set("ETag", etagOf(data))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(data)
	case r.Method == http.MethodPut:
		data, _ := io.ReadAll(r.Body)
		b.objs[key] = data
		w.Header().Set("ETag", etagOf(data))
		// The SDK checks its upload against this, as COS returns it.
		w.Header().Set("x-cos-hash-crc64ecma", strconv.FormatUint(crc64.Checksum(data, crc64.MakeTable(crc64.ECMA)), 10))
	case r.Method == http.MethodDelete:
		delete(b.objs, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		xmlError(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "")
	}
}

// selftest makes the calls of the Mac app's cosBackend through the SDK.
func selftest(base string) error {
	ctx := context.Background()
	u, _ := url.Parse(base)
	client := func(key string) *cos.Client {
		return cos.NewClient(&cos.BaseURL{BucketURL: u}, &http.Client{Timeout: 10 * time.Second, Transport: &cos.AuthorizationTransport{SecretID: secretID, SecretKey: key}})
	}
	c := client(secretKey)
	prefix := "self test/笔记+a~b/"
	want := map[string]string{}
	for i := 0; i < 8; i++ {
		k := fmt.Sprintf("%sdata/notes/n%d.json", prefix, i)
		resp, err := c.Object.Put(ctx, k, bytes.NewReader([]byte(fmt.Sprintf(`{"id":"n%d"}`, i))), &cos.ObjectPutOptions{ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: "application/octet-stream"}})
		if err != nil {
			return fmt.Errorf("put: %w", err)
		}
		want[k] = strings.Trim(resp.Header.Get("ETag"), `"`)
	}
	got := map[string]string{}
	marker := ""
	for {
		res, _, err := c.Bucket.Get(ctx, &cos.BucketGetOptions{Prefix: prefix + "data/", Marker: marker, MaxKeys: 1000})
		if err != nil {
			return fmt.Errorf("list: %w", err)
		}
		for _, o := range res.Contents {
			got[o.Key] = strings.Trim(o.ETag, `"`)
		}
		if !res.IsTruncated {
			break
		}
		if marker = res.NextMarker; marker == "" {
			marker = res.Contents[len(res.Contents)-1].Key
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		return fmt.Errorf("list: got %v, want %v", got, want)
	}
	resp, err := c.Object.Get(ctx, prefix+"data/notes/n3.json", nil)
	if err != nil {
		return fmt.Errorf("get: %w", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != `{"id":"n3"}` {
		return fmt.Errorf("get: %q", body)
	}
	if _, err := c.Object.Get(ctx, prefix+"missing.json", nil); !cos.IsNotFoundError(err) {
		return fmt.Errorf("missing object: %v", err)
	}
	for k := range want {
		if _, err := c.Object.Delete(ctx, k); err != nil {
			return fmt.Errorf("delete: %w", err)
		}
	}
	if _, err := c.Object.Delete(ctx, prefix+"missing.json"); err != nil {
		return fmt.Errorf("delete missing: %w", err)
	}
	_, err = client("wrong").Object.Get(ctx, prefix+"x", nil)
	if cerr, ok := cos.IsCOSError(err); !ok || cerr.Code != "SignatureDoesNotMatch" {
		return fmt.Errorf("wrong key: %v", err)
	}
	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8377", "listen address")
	page := flag.Int("page", 3, "objects per list page")
	self := flag.Bool("selftest", false, "drive the server through the SDK client first")
	flag.Parse()
	b := &bucket{objs: map[string][]byte{}, page: *page}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	go http.Serve(ln, b)
	if *self {
		if err := selftest("http://" + ln.Addr().String()); err != nil {
			log.Fatal("selftest: ", err)
		}
		b.mu.Lock()
		fmt.Printf("selftest ok: %d signed requests from the SDK client; %d objects left\n", len(b.seen), len(b.objs))
		b.mu.Unlock()
	}
	fmt.Println("listening on http://" + ln.Addr().String())
	select {}
}
