#!/usr/bin/env bash
# native/ios/scripts/pick-sim.sh — choose the iOS simulator CI builds and
# tests on, and print its xcodebuild destination on stdout:
#
#   platform=iOS Simulator,id=<UDID>
#
# Rule: an iPhone before anything else; among iPhones the newest iOS
# runtime, then the newest model generation (hardware modelIdentifier
# "iPhone18,3" → 18, else the first number in the name), then the shortest
# device-type name (the base model before Pro/Max), then a device that
# carries its type's name before one renamed. No iPhone → any iOS
# simulator (an iPad) by the same order. No iOS simulator at all but an
# iOS runtime → create one from the newest iPhone device type the newest
# runtime supports. Unavailable devices and runtimes never count, nor do
# the UI tests' own simulators or an iPhone Duo (below). The choice (name, runtime, UDID)
# goes to stderr.
#
#   XBIN_SIM="iPhone 17 Pro"   prefer this device name when it exists
#   XBIN_SIM_ENSURE=xbin-e2e   use the device of exactly this name, creating
#                              it (newest runtime, newest iPhone, as above)
#                              when there is none — a simulator of its own
#                              that a run may erase (mac-setup.sh, e2e)
#   XBIN_SIM_TYPE="iPhone Duo" a simulator it creates is of a device type
#                              whose name holds this, on the newest runtime
#                              that has one (mac-remote.sh XBIN_DUO=1: the
#                              Duo, though a newer runtime may bring a newer
#                              iPhone); none → the rule, and a warning
#
# The UI tests' own simulators — every name starting with xbin-e2e, and the
# XBIN_SIM_ENSURE name — are theirs alone: neither the rule nor XBIN_SIM
# picks one (it would tie with the stock model it was made from and win on
# its shorter name, and an e2e run erases it under whoever else uses it).
#
# An iPhone Duo (a device type named "… Duo") is never the rule's either,
# nor what it creates: its closed screen puts the bar at the side (D200), not
# the iPhone the builds, snapshots and tests mean. It is an iPhone of the
# newest generation with the shortest name, and from iOS 27.2 on it has a
# runtime of its own (iOS-27-2-iPhone19-4, "27.2" as the ordinary one is),
# where CoreSimulator makes an "iPhone Duo" for every user: under Xcode 27.2
# the rule took it (2026-11-30). XBIN_SIM naming one, XBIN_SIM_ENSURE and
# XBIN_SIM_TYPE still get one.
#
# Runs under macOS's bash 3.2 (no mapfile, no associative arrays). Needs
# python3 (Xcode's command line tools ship it) to read `simctl list -j`.
set -euo pipefail
# The Xcode whose simulators it picks: every script's (ci-lib.sh — XBIN_XCODE,
# else the newest release Xcode), also when run on its own.
# shellcheck source=SCRIPTDIR/ci-lib.sh
. "$(dirname "$0")/ci-lib.sh"

say() { echo "pick-sim: $*" >&2; }

command -v xcrun >/dev/null 2>&1 || { say "xcrun not found — this runs on macOS with Xcode"; exit 1; }
command -v python3 >/dev/null 2>&1 || { say "python3 not found"; exit 1; }

tmp=$(mktemp -d "${TMPDIR:-/tmp}/pick-sim.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# One listing: devices, device types, runtimes (and pairs).
xcrun simctl list -j >"$tmp/list.json"
# The runtimes this Xcode can run: none newer than its simulator SDK. A
# newer runtime another Xcode installed (the beta's iOS 27.1 on the Mac
# mini, 2026-10-26) is listed as available, but a device made on it is an
# "Incompatible device" (CoreSimulator 403) to this Xcode.
sdk=$(xcrun --sdk iphonesimulator --show-sdk-version 2>/dev/null || true)

# The picker, written out first: bash 3.2 mis-parses heredocs inside $(…).
cat >"$tmp/pick.py" <<'PY'
import json, os, re, sys

with open(sys.argv[1]) as f:
    data = json.load(f)
want = os.environ.get("XBIN_SIM", "")
ensure = os.environ.get("XBIN_SIM_ENSURE", "")
want_type = os.environ.get("XBIN_SIM_TYPE", "")
sdk = os.environ.get("XBIN_SIM_SDK", "")

def vkey(s):
    return tuple(int(x) for x in re.findall(r"\d+", s or ""))

runtimes = {}
for r in data.get("runtimes", []):
    ident = r.get("identifier", "")
    ios = r.get("platform") == "iOS" or ".SimRuntime.iOS-" in ident
    if ios and r.get("isAvailable", True):
        ver = r.get("version") or ident.rsplit("iOS-", 1)[-1].replace("-", ".")
        if sdk and vkey(ver)[:2] > vkey(sdk)[:2]:
            print("skipping %s: newer than this Xcode's simulator SDK (%s)" % (r.get("name", ver), sdk), file=sys.stderr)
            continue
        runtimes[ident] = {"version": ver, "name": r.get("name", "iOS " + ver),
                           "types": r.get("supportedDeviceTypes") or []}

dtypes = {t.get("identifier"): t for t in data.get("devicetypes", [])}

def family(name, type_id):
    t = dtypes.get(type_id) or {}
    fam = t.get("productFamily")
    if fam:
        return fam
    return "iPhone" if name.startswith("iPhone") else "other"

def generation(name, type_id):
    t = dtypes.get(type_id) or {}
    m = re.match(r"iPhone(\d+),(\d+)$", t.get("modelIdentifier", ""))
    if m:
        return int(m.group(1))
    m = re.search(r"\d+", name)
    return int(m.group(0)) if m else 0

def type_name(name, type_id):
    return (dtypes.get(type_id) or {}).get("name") or name

def duo(type_id, name=""):
    # an iPhone Duo (above), by its device type's name
    return "Duo" in ((dtypes.get(type_id) or {}).get("name") or name)

def rank(name, type_id, runtime_version):
    # Sorted descending: iPhones first, then newer runtime, newer
    # generation, shorter type name (base before Pro/Max), a device named
    # as its type before a renamed one; the name itself breaks the last tie.
    tname = type_name(name, type_id)
    return (family(name, type_id) == "iPhone", vkey(runtime_version),
            generation(name, type_id), -len(tname), name == tname,
            -len(name), [-ord(c) for c in name])

devices = []
for rid, devs in (data.get("devices") or {}).items():
    rt = runtimes.get(rid)
    if rt is None:
        continue
    for d in devs:
        if d.get("isAvailable") is False or not d.get("udid"):
            continue
        devices.append((d.get("name", ""), d.get("deviceTypeIdentifier", ""), rt, d["udid"]))

def emit(*fields):
    print("\t".join(fields))
    sys.exit(0)

if ensure:
    named = [d for d in devices if d[0] == ensure]
    if named:
        n, tid, rt, udid = max(named, key=lambda d: rank(d[0], d[1], d[2]["version"]))
        # kept on its runtime, said when a newer one has its type (a Duo made
        # on iOS 27.1 stays there under Xcode 27.2)
        newer = [r["name"] for r in runtimes.values() if vkey(r["version"]) > vkey(rt["version"])
                 and any(t.get("identifier") == tid for t in r["types"])]
        if newer:
            print("%s is on %s; %s has its device type too — delete it (xcrun simctl delete %s) and the next run makes it there"
                  % (n, rt["name"], max(newer, key=vkey), n), file=sys.stderr)
        emit("device", udid, "%s (%s)" % (n, rt["name"]))
    devices = []  # none of that name: create it below

# the UI tests' own simulators (a run erases them): nobody else's pick
def reserved(name):
    return name.startswith("xbin-e2e") or (ensure != "" and name == ensure)

if want and reserved(want):
    print("XBIN_SIM=%r is the UI tests' own simulator (an e2e run erases it); picking by the rule" % want, file=sys.stderr)
    want = ""
devices = [d for d in devices if not reserved(d[0])]

if want:
    named = [d for d in devices if d[0] == want]
    if named:
        n, tid, rt, udid = max(named, key=lambda d: rank(d[0], d[1], d[2]["version"]))
        emit("device", udid, "%s (%s)" % (n, rt["name"]))
    print("XBIN_SIM=%r is not an available iOS simulator; picking by the rule" % want, file=sys.stderr)
devices = [d for d in devices if not duo(d[1])]  # never the rule's (above)

if devices:
    n, tid, rt, udid = max(devices, key=lambda d: rank(d[0], d[1], d[2]["version"]))
    emit("device", udid, "%s (%s)" % (n, rt["name"]))

if not runtimes:
    print("no available iOS simulator runtime (xcodebuild -downloadPlatform iOS)", file=sys.stderr)
    sys.exit(3)

def creatable(rid):
    types = [(t.get("name", ""), t.get("identifier", "")) for t in runtimes[rid]["types"]]
    if not types:
        types = [(t.get("name", ""), t.get("identifier", "")) for t in dtypes.values()
                 if t.get("productFamily") in ("iPhone", "iPad")]
    return [t for t in types if t[1]]

# (not a runtime that is only the Duo's: iOS-27-2-iPhone19-4 ties with the
# ordinary iOS 27.2, and which comes first is the listing's order)
plain = [i for i in runtimes if any(not duo(t[1], t[0]) for t in creatable(i))]
rid = max(plain or list(runtimes), key=lambda i: vkey(runtimes[i]["version"]))
if want_type:
    having = [i for i in runtimes if any(want_type in t[0] for t in creatable(i))]
    if having:
        rid = max(having, key=lambda i: vkey(runtimes[i]["version"]))
    else:
        print("XBIN_SIM_TYPE=%r: no available runtime has such a device type; picking by the rule" % want_type, file=sys.stderr)
        want_type = ""
rt = runtimes[rid]
types = creatable(rid)
if want_type:
    types = [t for t in types if want_type in t[0]]
elif any(not duo(t[1], t[0]) for t in types):
    types = [t for t in types if not duo(t[1], t[0])]
else:
    print("iOS runtime %s has nothing but an iPhone Duo to create" % rt["name"], file=sys.stderr)
if not types:
    print("iOS runtime %s lists no device types to create a simulator from" % rt["name"], file=sys.stderr)
    sys.exit(3)
n, tid = max(types, key=lambda t: rank(t[0], t[1], rt["version"]))
emit("create", n, tid, rid, "%s (%s)" % (n, rt["name"]))
PY

choice=$(XBIN_SIM="${XBIN_SIM:-}" XBIN_SIM_ENSURE="${XBIN_SIM_ENSURE:-}" XBIN_SIM_TYPE="${XBIN_SIM_TYPE:-}" XBIN_SIM_SDK="$sdk" \
  python3 "$tmp/pick.py" "$tmp/list.json")
IFS=$'\t' read -r kind f1 f2 f3 f4 <<<"$choice"
case $kind in
device)
  udid=$f1 desc=$f2
  ;;
create)
  name=$f1 type_id=$f2 runtime_id=$f3 desc=$f4
  if [ -n "${XBIN_SIM_ENSURE:-}" ]; then
    say "no simulator named $XBIN_SIM_ENSURE; creating it: $desc"
    udid=$(xcrun simctl create "$XBIN_SIM_ENSURE" "$type_id" "$runtime_id")
    desc="$XBIN_SIM_ENSURE — $desc"
  else
    say "no iOS simulator exists; creating $desc"
    udid=$(xcrun simctl create "xbin-ci $name" "$type_id" "$runtime_id")
  fi
  ;;
*)
  say "unexpected picker output: $choice"
  exit 1
  ;;
esac

say "$desc $udid"
echo "platform=iOS Simulator,id=$udid"
