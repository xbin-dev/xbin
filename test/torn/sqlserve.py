# sqlserve.go once more, with SQLite's C library: one request a line, one reply.
import base64, hashlib, json, os, sqlite3, sys

conns = {}
BLOCK = 4096


def feed(h, v):
    if v is None:
        tag, b = b"n", b""
    elif isinstance(v, int):
        tag, b = b"i", str(v).encode()
    elif isinstance(v, str):
        tag, b = b"t", v.encode()
    elif isinstance(v, bytes):
        tag, b = b"b", v
    else:
        tag, b = b"?", f"{type(v).__name__} {v}".encode()
    h.update(tag + len(b).to_bytes(8, "big") + b)


def dump(c, skip):
    h, tables, total = hashlib.sha256(), [], 0
    for v in c.execute("SELECT type, name, tbl_name, coalesce(sql,'') FROM sqlite_schema ORDER BY type, name").fetchall():
        if v[2] in skip:
            continue
        for s in v:
            feed(h, s)
        if v[0] == "table":
            tables.append(v[1])
    for t in sorted(tables):
        feed(h, "table " + t)
        for row in c.execute(f'SELECT * FROM "{t}" NOT INDEXED'):
            total += 1
            for v in row:
                feed(h, v)
    return f"{len(tables)} tables, {total} rows, {h.hexdigest()[:24]}"


def change(c, longer):
    qs = ["BEGIN IMMEDIATE"]
    for (t,) in c.execute("SELECT name FROM pragma_table_list WHERE schema='main' AND type='table' AND name NOT LIKE 'sqlite_%'").fetchall():
        sets = []
        for (n,) in c.execute(f"SELECT name FROM pragma_table_info('{t}') WHERE upper(type)='TEXT' AND pk=0").fetchall():
            to = f"\"{n}\"||'x'" if longer else f'substr("{n}",1,length("{n}")-1)'
            sets.append(f"\"{n}\"=CASE WHEN \"{n}\"<>'' THEN {to} ELSE \"{n}\" END")
        if sets:
            qs.append(f'UPDATE "{t}" SET ' + ", ".join(sets))
    for q in qs + ["COMMIT"]:
        c.execute(q)


def first(c, q):
    rows = c.execute(q).fetchall()
    return " ".join("<nil>" if v is None else str(v) for v in rows[0]) if rows else ""


def files(rq, rp):
    do, path = rq["do"], rq["path"]
    if do == "write":
        fd = os.open(path, os.O_WRONLY | os.O_CREAT, 0o644)
        try:
            os.pwrite(fd, base64.b64decode(rq.get("data") or ""), rq.get("off", 0))
            if rq.get("sync"):
                os.fsync(fd)
        finally:
            os.close(fd)
    elif do == "truncate":
        os.truncate(path, rq.get("size", 0))
    elif do == "rename":
        os.rename(path, rq["to"])
    elif do == "remove":
        os.remove(path)
    elif do == "mkdir":
        os.makedirs(path, 0o755, exist_ok=True)
    elif do == "syncdir":
        fd = os.open(path, os.O_RDONLY)
        os.fsync(fd)
        os.close(fd)
    elif do == "list":
        rp["names"] = sorted(os.listdir(path))
    elif do == "read":
        fd = os.open(path, os.O_RDONLY)
        rp["size"], rp["blocks"] = os.fstat(fd).st_size, []
        for off in range(0, rp["size"], BLOCK):
            try:
                rp["blocks"].append({"data": base64.b64encode(os.pread(fd, BLOCK, off)).decode()})
            except OSError as e:
                rp["blocks"].append({"err": str(e)})
        os.close(fd)
    else:
        raise ValueError("what is " + do + "?")


def work(rq, rp):
    do = rq["do"]
    if do == "open":
        conns[rq["conn"]] = sqlite3.connect(rq["path"], isolation_level=None)
    elif do == "close":
        c = conns.pop(rq["conn"], None)
        if c:
            c.close()
    elif do == "run":
        rp["text"] = first(conns[rq["conn"]], rq["sql"])
    elif do == "dump":
        rp["text"] = dump(conns[rq["conn"]], rq.get("skip") or [])
    elif do == "check":
        rp["text"] = first(conns[rq["conn"]], "PRAGMA integrity_check(5)")
    elif do == "change":
        change(conns[rq["conn"]], rq.get("size", 0) > 0)
    else:
        files(rq, rp)


for line in sys.stdin:
    rp = {}
    try:
        work(json.loads(line), rp)
    except sqlite3.Error as e:
        rp["err"], rp["code"] = str(e) or "?", getattr(e, "sqlite_errorcode", 1)
    except Exception as e:
        rp["err"] = f"{type(e).__name__}: {e}"
    print(json.dumps(rp), flush=True)
