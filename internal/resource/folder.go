package resource

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"skalet.app/skalet/internal/owner"
)

type Binding struct {
	Port        int    `json:"port"`
	Certificate []byte `json:"certificate"`
	Secret      string `json:"secret"`
	Write       bool   `json:"write"`
}

// ListenFolder opens the chosen directory as the OS owner. Only the gateway receives the broker credential.
func ListenFolder(ctx context.Context, dir string, write bool) (Binding, func(), error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Binding{}, nil, err
	}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		_ = root.Close()
		return Binding{}, nil, err
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(1, 0, 0), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, private)
	if err != nil {
		_ = root.Close()
		return Binding{}, nil, err
	}
	var listen net.ListenConfig
	l, err := listen.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		_ = root.Close()
		return Binding{}, nil, err
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		_ = l.Close()
		_ = root.Close()
		return Binding{}, nil, errors.New("expected a TCP listener")
	}
	b := Binding{addr.Port, der, rand.Text(), write}
	h := &http.Server{Handler: folderHandler(root, b), ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, MaxHeaderBytes: 8192,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: private}}}}
	go func() { _ = h.ServeTLS(l, "", "") }()
	return b, func() { _ = h.Close(); _ = l.Close(); _ = root.Close() }, nil
}

func FolderURL(port int, op, name string) string {
	return "https://127.0.0.1:" + strconv.Itoa(port) + "/share?" + url.Values{"op": {op}, "path": {name}}.Encode()
}

func folderHandler(root *os.Root, b Binding) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/share" || !owner.Equal(r.Header.Get("Authorization"), "Bearer "+b.Secret) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		op, name := r.URL.Query().Get("op"), r.URL.Query().Get("path")
		if !validPath(op, name) {
			http.Error(w, "Invalid relative path", http.StatusBadRequest)
			return
		}
		if (op == "write" || op == "mkdir") && !b.Write {
			http.Error(w, "Read-only folder", http.StatusForbidden)
			return
		}
		switch op {
		case "read", "list":
			readFolder(w, root, op, name)
		case "write", "mkdir":
			ServeChange(w, root, op, name, r.Body)
		default:
			http.Error(w, "Unknown operation", http.StatusBadRequest)
		}
	}
}

// validPath is a clean relative path below a folder's root, for op: only a listing names the root itself.
func validPath(op, name string) bool {
	return fs.ValidPath(name) && !strings.ContainsAny(name, `\:`) && (name != "." || op == "list") && len(name) <= 4096
}

// ServeReadOnly answers a read or a list of a relative path below root, as a folder shared without write is answered:
// regular files and folders only, nothing outside root, a file 8 MiB at most.
func ServeReadOnly(w http.ResponseWriter, root *os.Root, op, name string) {
	if (op != "read" && op != "list") || !validPath(op, name) {
		http.Error(w, "Invalid operation or relative path", http.StatusBadRequest)
		return
	}
	readFolder(w, root, op, name)
}

// ServeChange answers a write or a mkdir of a relative path below root, as a folder shared with write is answered: a
// file 8 MiB at most, put in its place whole, or a folder, in a folder that is there.
func ServeChange(w http.ResponseWriter, root *os.Root, op, name string, body io.Reader) {
	if (op != "write" && op != "mkdir") || !validPath(op, name) {
		http.Error(w, "Invalid operation or relative path", http.StatusBadRequest)
		return
	}
	var err error
	if op == "mkdir" {
		err = root.Mkdir(name, 0700)
	} else {
		err = writeFile(root, name, body)
	}
	if err != nil {
		http.Error(w, "Could not change the selected entry", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readFolder(w http.ResponseWriter, root *os.Root, op, name string) {
	info, err := root.Stat(name)
	if err != nil || (op == "list" && !info.IsDir()) || (op == "read" && !info.Mode().IsRegular()) {
		http.Error(w, "Entry unavailable", http.StatusNotFound)
		return
	}
	f, err := root.OpenFile(name, os.O_RDONLY|nonblock, 0)
	if err != nil {
		http.Error(w, "Entry unavailable", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		http.Error(w, "Entry changed", http.StatusConflict)
		return
	}
	if op == "read" {
		data, err := Read(f)
		if err != nil {
			http.Error(w, "File unavailable or too large", http.StatusRequestEntityTooLarge)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data) // #nosec G705 -- raw file bytes with an octet-stream content type on a mutually authenticated loopback exchange.
		return
	}
	// Reject an oversized listing instead of returning a silently incomplete directory.
	rows, err := f.ReadDir(4097)
	if len(rows) > 4096 || (err != nil && !errors.Is(err, io.EOF)) {
		http.Error(w, "Directory unavailable or too large", http.StatusRequestEntityTooLarge)
		return
	}
	type entry struct {
		Name      string `json:"name"`
		Directory bool   `json:"directory"`
	}
	out := []entry{}
	for _, row := range rows {
		if row.IsDir() || row.Type().IsRegular() {
			out = append(out, entry{row.Name(), row.IsDir()})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func writeFile(root *os.Root, name string, r io.Reader) error {
	data, err := Read(r)
	if err != nil {
		return err
	}
	tmp := path.Join(path.Dir(name), ".skalet-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
