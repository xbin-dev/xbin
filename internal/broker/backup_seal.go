package broker

// backup_seal.go — sealed archives in backup and restore
// (plans/partitions/11-backup-encryption.md §1, §4; PD-56). Every archive
// xbind writes while a vault barrier is set up is sealed under its
// subject's backup key (backupkeys.go): the main archive under tile:, the
// scope's main data — split out into an archive of its own, .data.<TileKey>
// — under ns:<main namespace>, a deployment's data under its namespace's.
// Every restore opens archives through backup.Open, so a plaintext archive
// of any age restores as it always did, and a sealed one is authenticated
// whole before anything is written.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// archiveSeal is what an archive is sealed as: its key's subject (and the
// tile the subject belongs to) and the header's kind; and whose data it is, in
// words.
type archiveSeal struct{ subject, tile, kind, of string }

func mainSeal(tile string) archiveSeal {
	return archiveSeal{tileSubject(tile), tile, backup.KindMain, tile}
}

func dataSeal(tile string) archiveSeal {
	return archiveSeal{nsSubject(tile, util.MainDeployment), tile, backup.KindData, tile}
}

func deploymentSeal(tile, dep string) archiveSeal {
	return archiveSeal{nsSubject(tile, dep), tile, backup.KindDeployment, deploymentOf(tile, dep)}
}

// dataArchiveKey is tile's data archive's key: .data.<TileKey>, which no
// CompKey equals (none starts with ".") and no deployment archive's either.
func dataArchiveKey(tile string) string { return ".data." + util.TileKey(tile) }

// putArchive streams the archive write builds to provider under key —
// sealed as s while a vault barrier is set up, today's tar without one —
// answering the version the archiver assigned. A sealed vault fails every
// archive: none can be sealed without the DEK.
func (b *Broker) putArchive(provider, key string, s archiveSeal, write func(*backup.Writer) error) (string, error) {
	v, _, err := b.putSealed(provider, key, s, write)
	return v, err
}

// putSealed is putArchive, also answering the id of the subkey the archive
// is sealed under ("" for a plaintext one).
//
// Whether the archive is whole is the writer's to say, not the archiver's: one
// that doesn't notice that its upload was cut short answers a version all the
// same. That version is deleted again.
func (b *Broker) putSealed(provider, key string, s archiveSeal, write func(*backup.Writer) error) (string, string, error) {
	sealed, err := b.sealing()
	if err != nil {
		return "", "", err
	}
	var id string
	var subkey []byte
	if sealed {
		if id, subkey, err = b.backupKeys().subkeyFor(s.subject, s.tile); err != nil {
			return "", "", fmt.Errorf("backup key: %w", err)
		}
	}
	// One that takes nothing any more, or doesn't answer, is an error in the end,
	// and somebody hears of it: the backup would never be through, nor another one
	// of the tile.
	ctx, giveUp := context.WithCancelCause(b.backupCtx(s.tile))
	defer giveUp(nil)
	idle := time.AfterFunc(archiverIdle, func() {
		giveUp(fmt.Errorf("archiver %s has taken nothing of it for %v, and hasn't answered", provider, archiverIdle))
	})
	defer idle.Stop()
	pr, pw := io.Pipe()
	var lost backup.Unreadable
	written := make(chan error, 1)
	go func() {
		err := func() error {
			var out io.Writer = takenBy{pw, idle}
			var sw io.WriteCloser
			if sealed {
				var err error
				sw, err = backup.NewSealedWriter(out, subkey, id, s.kind)
				clear(subkey) // the archive's key is derived; the subkey isn't needed again
				if err != nil {
					return err
				}
				out = sw
			}
			bw := backup.NewWriter(out)
			if err := write(bw); err != nil {
				return err
			}
			lost = bw.Unreadable()
			if err := bw.Close(); err != nil || sw == nil {
				return err
			}
			return sw.Close()
		}()
		pw.CloseWithError(err)
		written <- err
	}()
	code, resp, err := b.archiveCall(ctx, "PUT", provider, "/archive/"+key, pr, id)
	pr.Close() // an archiver that answers without reading the body releases the writer
	werr := <-written
	var out struct{ Version string }
	_ = json.Unmarshal(resp, &out)
	switch cut := errors.Is(werr, io.ErrClosedPipe); {
	case ctx.Err() != nil: // an act needed what it had, or nobody is at the other end, whoever noticed
		err = context.Cause(ctx)
	case werr != nil && !cut:
		err = werr
	case err != nil:
	case code >= 400:
		err = fmt.Errorf("archiver %s: %s", provider, firstLine(string(resp)))
	case cut:
		err = fmt.Errorf("archiver %s answered before it had read the whole archive", provider)
	}
	if err != nil {
		if code < 400 && archiveVersion.MatchString(out.Version) {
			short, end := context.WithTimeout(context.Background(), archiverPatience) // (ctx may be over)
			_, _, _ = b.archiveCall(short, "DELETE", provider, "/archive/"+key+"/versions/"+out.Version, nil, "")
			end()
		}
		return "", "", err
	}
	b.noteArchived(provider, s, key, out.Version, lost)
	return out.Version, id, nil
}

// archiverIdle is how long an archiver may take nothing of an archive, or not
// answer once it has all of it.
var archiverIdle = time.Hour

// takenBy is the writing end of an upload: what is written was taken.
type takenBy struct {
	*io.PipeWriter
	idle *time.Timer
}

func (w takenBy) Write(p []byte) (int, error) {
	n, err := w.PipeWriter.Write(p)
	w.idle.Reset(archiverIdle)
	return n, err
}

// headerBackupSubkey is proxy.HeaderBackupSubkey (the proxy's tests import
// the broker, so the broker doesn't import the proxy).
const headerBackupSubkey = "X-XBin-Backup-Subkey"

// archiveCall is archiveDo until ctx ends, whose cause is the error then, and
// carrying the subkey a sealed archive is under, if it is one
// (X-XBin-Backup-Subkey, which the proxy sets from the context after
// stripping any a request carried; set here too for an archiver wired in
// without the proxy).
func (b *Broker) archiveCall(ctx context.Context, method, provider, apiPath string, body io.Reader, subkey string) (int, []byte, error) {
	if b.ProxyHandler == nil {
		return 0, nil, fmt.Errorf("no proxy wired")
	}
	req, as := httptest.NewRequest(method, "/api/"+provider+apiPath, body), auth.WithPrincipal(ctx, auth.Principal{Owner: true})
	if subkey != "" {
		as = auth.WithBackupSubkey(as, subkey)
		req.Header.Set(headerBackupSubkey, subkey)
	}
	rec := httptest.NewRecorder()
	b.ProxyHandler.ServeHTTP(rec, req.WithContext(as))
	return rec.Code, rec.Body.Bytes(), context.Cause(ctx)
}

// splitBackup is what one sealed backup's main archive (schema 3) names:
// the random id its data archive shares, and that data archive (nil when
// the tile doesn't root its scope, or the scope declares no resource).
type splitBackup struct {
	id   string
	data *backup.DataRef
}

// putDataArchive writes root tile c's main data into its data archive
// (schema 3, kind data), answering what its main archive names. The
// archiver's version must be one xbind can fetch again: a main archive
// naming any other would restore without its data, so the backup fails
// before the main archive is written.
func (b *Broker) putDataArchive(c *registry.Component, provider string) (*splitBackup, error) {
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	sp := &splitBackup{id: hex.EncodeToString(rnd[:])}
	scope, isRoot := b.Reg.Scope(c.Path)
	if !isRoot {
		return sp, nil // no data of its own
	}
	declared := b.mainDeclared(c.Path, scope).Resources
	if len(declared) == 0 {
		return sp, nil // no data: no data archive
	}
	data, err := b.holdData(nsOf(c.Path, util.MainDeployment), declared)
	if err != nil {
		return nil, err
	}
	defer data.drop()
	key := dataArchiveKey(c.Path)
	v, id, err := b.putSealed(provider, key, dataSeal(c.Path), func(bw *backup.Writer) error { return b.writeDataArchive(bw, c, sp.id, data) })
	if err != nil {
		return nil, fmt.Errorf("archiving its data: %w", err)
	}
	if !archiveVersion.MatchString(v) {
		return nil, fmt.Errorf("archiving its data: archiver %s answered the PUT with version %q, which xbind can't fetch again (a PUT answers {\"version\": \"…\"} of letters, digits and ._:-, at most 128): no backup names what it stored", provider, v)
	}
	sp.data = &backup.DataRef{Key: key, Version: v, Subkey: id}
	return sp, nil
}

// writeDataArchive is a data archive: the manifest, then the scope's main
// data as a schema-1 main archive lays it out.
func (b *Broker) writeDataArchive(bw *backup.Writer, c *registry.Component, backupID string, data *archiveData) error {
	m := backup.Manifest{Schema: backup.SchemaSplit, Kind: backup.KindData, Component: c.Path, Scope: c.Path, ScopeRoot: true,
		Resources: data.resources(), XBinVersion: b.Version, Created: time.Now().UTC().Format(time.RFC3339), Includes: []string{"data"},
		BackupID: backupID, SealedData: b.sealedDataFormat(c.Path)}
	if err := bw.Manifest(m); err != nil {
		return err
	}
	return b.writeData(bw, data)
}

// fetchArchive GETs one version of key from provider.
func (b *Broker) fetchArchive(ctx context.Context, provider, key, version string) ([]byte, error) {
	code, body, err := b.archiveCall(ctx, "GET", provider, "/archive/"+key+"/versions/"+version, nil, "")
	switch {
	case err != nil:
		return nil, err
	case code == http.StatusNotFound:
		return nil, fmt.Errorf("archiver %s has no version %s of %s: %w", provider, version, key, errArchiveGone)
	case code >= 400:
		return nil, fmt.Errorf("archiver %s: %s", provider, firstLine(string(body)))
	}
	return body, nil
}

var errArchiveGone = errors.New("not found")

// openArchive reads an archive fetched whole: a sealed one is authenticated
// end to end first, so a damaged or tampered one is refused before any of
// it is used; a plaintext one reads as it always did.
func (b *Broker) openArchive(body []byte) (*backup.Reader, error) {
	keys := b.backupKeyFunc()
	if backup.IsSealed(body) {
		r, _, err := backup.OpenSealed(bytes.NewReader(body), keys)
		if err == nil {
			_, err = io.Copy(io.Discard, r)
		}
		if err != nil {
			return nil, err
		}
	}
	return backup.Open(bytes.NewReader(body), keys)
}

// dataMissingError is why a split main archive's data isn't restored when
// its data archive is gone though its key isn't erased — the archiver
// lost it, or deleted it after answering the main archive's PUT with an
// error — or the main archive names a version no archiver URL can.
type dataMissingError struct{ why string }

func (e dataMissingError) Error() string {
	return "this backup's data archive is missing (" + e.why + ")"
}

// openDataArchive opens the data archive main archive m of comp names. One
// whose key was erased — whether or not the archiver still holds it — and
// one that is missing answer why as gone (an erasedError, a
// dataMissingError) and no error: the main archive restores without it, and
// says so. One that is there must be the one m's backup wrote: sealed
// under the key m names, with m's backup id.
func (b *Broker) openDataArchive(provider, comp string, m backup.Manifest) (r *backup.Reader, gone, err error) {
	ref := m.Data
	switch {
	case ref.Key != dataArchiveKey(comp):
		return nil, nil, fmt.Errorf("the archive names data archive %q, not %s's", ref.Key, comp)
	case !archiveVersion.MatchString(ref.Version):
		return nil, dataMissingError{fmt.Sprintf("the backup names version %q of it, which no archiver URL can", ref.Version)}, nil
	}
	erased := func(err error) bool {
		var e erasedError
		if errors.As(err, &e) {
			gone = e
			return true
		}
		return false
	}
	body, err := b.fetchArchive(context.Background(), provider, ref.Key, ref.Version)
	if err != nil {
		if !errors.Is(err, errArchiveGone) {
			return nil, nil, fmt.Errorf("its data archive: %w", err)
		}
		if ref.Subkey != "" {
			if _, kerr := b.backupKeys().lookup(ref.Subkey); erased(kerr) {
				return nil, gone, nil // its versions were collected after the erase
			}
		}
		return nil, dataMissingError{fmt.Sprintf("archiver %s has no version %s of %s", provider, ref.Version, ref.Key)}, nil
	}
	if h, sealed, herr := backup.ReadSealHeader(bytes.NewReader(body)); herr == nil && ref.Subkey != "" && (!sealed || h.Subkey != ref.Subkey) {
		return nil, nil, fmt.Errorf("its data archive %s %s isn't the one this backup wrote: it isn't sealed under the backup key the backup names", ref.Key, ref.Version)
	}
	if r, err = b.openArchive(body); err != nil {
		if erased(err) {
			return nil, gone, nil
		}
		return nil, nil, fmt.Errorf("its data archive: %w", err)
	}
	dm := r.M
	switch {
	case !dm.DataArchive() || dm.Component != comp || !dm.ScopeRoot || dm.Scope != comp:
		return nil, nil, fmt.Errorf("its data archive %s %s isn't %s's data", ref.Key, ref.Version, comp)
	case m.BackupID != "" && dm.BackupID != m.BackupID:
		return nil, nil, fmt.Errorf("its data archive %s %s isn't the one this backup wrote: another backup's", ref.Key, ref.Version)
	}
	return r, nil, nil
}

// extractMember answers one member of comp's archive version: POST /restore
// with file; and, in words, which blocks of it are zeros because they couldn't
// be read. xbind reads every archive itself — an archiver can't parse a
// sealed one — following a split main archive's data pointer for data/….
func (b *Broker) extractMember(comp, version, name string) (data []byte, lacks string, code int, err error) {
	comp = strings.Trim(strings.TrimSpace(comp), "/")
	if err := sealedNone(comp, "its backup is restored whole; a file is never read out of it"); err != nil {
		// its archive is its data, which only the component reads (D227):
		// refused here, where a member would be read out, whatever the
		// handler checked
		return nil, "", http.StatusBadRequest, err
	}
	provider := b.archiveProvider(comp)
	if provider == "" {
		return nil, "", http.StatusBadGateway, fmt.Errorf("no archiver bound for %q", comp)
	}
	body, err := b.fetchArchive(context.Background(), provider, backupKey(comp), version)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, errArchiveGone) {
			code = http.StatusNotFound
		}
		return nil, "", code, err
	}
	br, err := b.openArchive(body)
	if err != nil {
		return nil, "", http.StatusConflict, err
	}
	if br.M.PartitionArchive() { // an archiver's swap: a person's partition is never read out (G2)
		return nil, "", http.StatusConflict, fmt.Errorf("the archiver served a person's partition archive as %s's: refused", comp)
	}
	if br.M.Component != comp { // another swap: one component's archive served as another's
		return nil, "", http.StatusConflict, fmt.Errorf("the archiver served an archive of %q as %s's: refused", br.M.Component, comp)
	}
	if strings.HasPrefix(name, backup.DataPrefix) && br.M.Data != nil {
		dr, gone, err := b.openDataArchive(provider, comp, br.M)
		switch {
		case err != nil:
			return nil, "", http.StatusConflict, err
		case errors.As(gone, new(dataMissingError)):
			return nil, "", http.StatusNotFound, gone
		case gone != nil:
			return nil, "", http.StatusConflict, gone
		}
		br = dr
	}
	if name == backup.ManifestName {
		data, _ := json.MarshalIndent(br.M, "", "  ")
		return data, "", http.StatusOK, nil
	}
	found := false
	for {
		n, rd, err := br.Next()
		switch {
		case err == io.EOF && name == backup.UnreadableName && len(br.Lost.Parts) > 0:
			data, _ := json.MarshalIndent(br.Lost, "", "  ")
			return data, "", http.StatusOK, nil
		case err != nil && found: // the list of what couldn't be read comes last; an archive that is cut short after the file has none
			return data, lostBlocks(br.Lost, name), http.StatusOK, nil
		case err == io.EOF:
			return nil, "", http.StatusNotFound, fmt.Errorf("no such file in this version: %s", name)
		case err != nil:
			return nil, "", http.StatusConflict, err
		case n == name:
			if data, err = io.ReadAll(rd); err != nil {
				return nil, "", http.StatusConflict, err
			}
			found = true
		}
	}
}
