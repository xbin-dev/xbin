package gitsrc

import "time"

// The bounds of a run (spec §2.2).
const (
	lsRemoteTimeout = 25 * time.Second
	fetchTimeout    = 5 * time.Minute
	// lsRemoteMax bounds what one ls-remote may say: a few MiB is tens of
	// thousands of refs (a line is an id, a tab and a name). Only what is
	// asked for is said (HEAD, the branches named, refs/tags/*; protocol
	// v2 filters at the remote), so a host's millions of review refs never
	// count; a repository with more tags than fit is refused with a
	// sentence (ErrUnreachable wrapping confine.ErrOutputCap), never read
	// cut short.
	lsRemoteMax = 4 << 20
	// listMax bounds a local listing of a fetched tree (ls-tree, rev-list):
	// far past checkpoint admission's 200 000 entries.
	listMax = 64 << 20
	// publishDepth: Publishes counts a commit as still published while it
	// is the branch's head or at most this many commits behind it.
	publishDepth = 1000
)

// gitConfig are the -c pairs every git run carries. git reads no system or
// global file (gitEnv), and a stage's own config is xbind's (stageConfig):
// the fetched repository's configuration never reaches this side of the
// wire. The list pins what a default would otherwise leave open.
//
// Transports: https, http, ssh and git only (protocol.allow=never plus the
// four), whatever a redirect or a submodule names.
//
// Nothing runs a command: no hooks, no fsmonitor, no credential helper or
// askpass (a prompt fails at once), no pager; ssh in batch mode with strict
// host keys, so a missing key or an unknown host fails rather than asks.
// No submodule is ever fetched.
//
// Every object fetched is checked (fetch.fsckObjects): a tree entry named
// ".git" or "..", or holding a "/" — what would write outside the tile when
// the tree is materialized or seeded into a work tree — or a .gitmodules
// that aims a later `git submodule` somewhere hostile refuses the fetch.
// The checks that only fault old repositories' metadata (dates, names and
// e-mail addresses in commit and tag headers, zero-padded or
// group-writable file modes) are ignored: they say nothing about what the
// tree writes, and refusing them would refuse real repositories.
//
// What a fetch receives is kept as the pack it came in, never unpacked into
// loose objects (fetch.unpackLimit=1): the stage's objects/pack is then all
// that grows, and one listing of it measures a fetch while it runs.
//
// No background or automatic maintenance, no commit-graph writes.
var gitConfig = []string{
	"protocol.allow=never",
	"protocol.https.allow=always",
	"protocol.http.allow=always",
	"protocol.ssh.allow=always",
	"protocol.git.allow=always",
	"protocol.file.allow=never",
	"protocol.ext.allow=never",
	"core.hooksPath=/dev/null",
	"core.fsmonitor=false",
	"core.untrackedCache=false",
	"core.attributesFile=/dev/null",
	"core.excludesFile=/dev/null",
	"core.pager=cat",
	"core.quotePath=false",
	"core.protectNTFS=true",
	"core.protectHFS=true",
	"core.sshCommand=ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=20 -o LogLevel=ERROR", // errors alone: no server banner (errors.go sshLine)
	"credential.helper=",
	"credential.interactive=never",
	"safe.directory=*",
	"commit.gpgsign=false",
	"tag.gpgsign=false",
	"http.followRedirects=false", // a redirect is the far end choosing where xbind dials next: xbind follows it itself, each hop judged (moved.go)
	"submodule.recurse=false",
	"fetch.recurseSubmodules=false",
	"fetch.writeCommitGraph=false",
	"fetch.showForcedUpdates=false",
	"fetch.unpackLimit=1", // every object fetched stays in a pack: one directory says how much came (budget.go)
	"fetch.fsckObjects=true",
	"fetch.fsck.badDate=ignore",
	"fetch.fsck.badDateOverflow=ignore",
	"fetch.fsck.badTimezone=ignore",
	"fetch.fsck.zeroPaddedDate=ignore",
	"fetch.fsck.missingSpaceBeforeDate=ignore",
	"fetch.fsck.missingEmail=ignore",
	"fetch.fsck.badEmail=ignore",
	"fetch.fsck.badName=ignore",
	"fetch.fsck.missingNameBeforeEmail=ignore",
	"fetch.fsck.missingSpaceBeforeEmail=ignore",
	"fetch.fsck.multipleAuthors=ignore",
	"fetch.fsck.missingTaggerEntry=ignore",
	"fetch.fsck.badTagName=ignore",
	"fetch.fsck.nulInCommit=ignore",
	"fetch.fsck.zeroPaddedFilemode=ignore",
	"fetch.fsck.badFilemode=ignore",
	"gc.auto=0",
	"gc.autoDetach=false",
	"maintenance.auto=false",
	"maintenance.autoDetach=false",
	"advice.detachedHead=false",
}

// gitEnv is every run's environment: no system or global config, no
// attributes file of the system's, no replace refs, never a prompt or an
// askpass program (an empty GIT_ASKPASS stops git looking further), no
// optional locks, never a lazy fetch of a missing object (a fetch here
// names every object it wants; a run that reads a stage must not dial
// out), a fixed locale.
var gitEnv = []string{
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_CONFIG_GLOBAL=/dev/null",
	"GIT_ATTR_NOSYSTEM=1",
	"GIT_NO_REPLACE_OBJECTS=1",
	"GIT_TERMINAL_PROMPT=0",
	"GIT_ASKPASS=",
	"SSH_ASKPASS=",
	"SSH_ASKPASS_REQUIRE=never",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_NO_LAZY_FETCH=1",
	"LC_ALL=C",
}
