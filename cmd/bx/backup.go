package main

// bx backup, backups, restore: a tile's archives (POST /api/xbin/backup, GET
// /api/xbin/backups, POST /api/xbin/restore; docs/overview/14-lifecycle.md).
// Their keys are backupkeys.go's, a person's partition partitionbackup.go's.

import (
	"fmt"
	"io"
	"os"
)

func cmdBackup(args []string) error {
	if len(args) >= 2 && args[0] == "keys" {
		return cmdBackupKeys(args[1:]) // sealed backups' keys (backupkeys.go)
	}
	if len(args) >= 2 && args[0] == "erase" {
		return cmdBackupErase(args[1:])
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: bx backup <component>")
	}
	var out struct {
		Version    string
		Partitions *partitionBackupsAnswer `json:"partitions"` // partitionbackup.go
		Unreadable []string                // what the archives lack: it couldn't be read
	}
	if err := apiJSON("POST", "/api/xbin/backup", map[string]string{"component": args[0]}, &out); err != nil {
		return err
	}
	fmt.Printf("backed up %s → version %s\n", args[0], out.Version)
	for _, what := range out.Unreadable {
		fmt.Fprintln(os.Stderr, "bx: warning: this can't be read, so the backup lacks it: "+what)
	}
	return out.Partitions.report(args[0])
}

func cmdBackups(args []string) error {
	if hasFlag(args, "--partition") {
		return cmdBackupsPartition(args) // a person's partition's (partitionbackup.go)
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: bx backups <component>")
	}
	var out struct {
		Versions []struct {
			Version    string `json:"version"`
			Time       string `json:"time"`
			Size       int64  `json:"size"`
			Incomplete bool   `json:"incomplete"`
		} `json:"versions"`
	}
	if err := apiJSON("GET", "/api/xbin/backups?component="+queryPath(args[0]), nil, &out); err != nil {
		return err
	}
	if len(out.Versions) == 0 {
		fmt.Println("no backups")
		return nil
	}
	for _, v := range out.Versions {
		fmt.Printf("%-32s %s\t%d bytes%s\n", v.Version, v.Time, v.Size, incompleteWord(v.Incomplete))
	}
	return nil
}

// cmdRestore restores a whole version or a single file (--file):
//
//	bx restore <component> [--version v] [--confirm <date>]
//	bx restore <component> --file <path> [--version v]   (streams the file to stdout)
//	bx restore <tile> --partition …                       a person's partition (partitionbackup.go)
//
// --confirm names the tile's last partition mode switch (its date) when
// the backup is older than it (docs/partitions.md §Backups).
func cmdRestore(args []string) error {
	if hasFlag(args, "--partition") {
		return cmdRestorePartition(args)
	}
	var comp, version, file, confirm string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--version":
			i++
			if i < len(args) {
				version = args[i]
			}
		case "--file":
			i++
			if i < len(args) {
				file = args[i]
			}
		case "--confirm":
			var err error
			if confirm, err = nextArg(args, &i); err != nil {
				return fmt.Errorf("--confirm needs the date of the tile's partition mode switch (YYYY-MM-DD), as the refusal names it")
			}
		default:
			if isFlag(args[i]) {
				if err := unknownFlag("restore", args[i], true); err != nil {
					return err
				}
				continue
			}
			comp = args[i]
		}
	}
	if comp == "" {
		return fmt.Errorf("usage: bx restore <component> [--version v] [--file path] [--confirm <date>]")
	}
	body := map[string]string{"component": comp, "version": version, "file": file}
	if confirm != "" {
		body["confirm"] = confirm // an xbind without partitions refuses the field (400): predatesConfirm
	}
	if file != "" {
		resp, err := api("POST", "/api/xbin/restore", body)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return fmt.Errorf("%s", resp.Status)
		}
		if lacks := resp.Header.Get("X-XBin-Unreadable"); lacks != "" {
			fmt.Fprintf(os.Stderr, "bx: warning: %s: %s couldn't be read when it was backed up, so there are zeros in the file\n", file, lacks)
		}
		_, err = io.Copy(os.Stdout, resp.Body)
		return err
	}
	var out notRestored
	if err := apiJSON("POST", "/api/xbin/restore", body, &out); err != nil {
		return predatesConfirm(err, confirm)
	}
	fmt.Printf("restored %s\n", comp)
	out.warn()
	return nil
}

// incompleteWord is what the line of a backup that lacks something ends with.
func incompleteWord(is bool) string {
	if is {
		return "\tincomplete"
	}
	return ""
}

// notRestored is what a restore's answer says it couldn't bring back.
type notRestored struct {
	DataErased, DataMissing string
	Unreadable              string // of the backup: it couldn't be read when it was made
}

func (n notRestored) warn() {
	if n.Unreadable != "" {
		n.Unreadable = "the backup lacks what couldn't be read when it was made: " + n.Unreadable
	}
	for _, what := range []string{n.DataErased, n.DataMissing, n.Unreadable} {
		if what != "" {
			fmt.Fprintln(os.Stderr, "bx: warning: "+what)
		}
	}
}
