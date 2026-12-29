"""Reports: figures over the orders of the shop, asked of the Orders tile each time."""
import csv
import http.client
import io
import json
import os
import signal
import socket
import threading
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingMixIn, UnixStreamServer
from urllib.parse import parse_qs, urlparse


class Gateway(http.client.HTTPConnection):
    """A connection to xbind, which passes calls on to other tiles."""

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.connect(os.environ["XBIN_GATEWAY"])


def orders():
    """Every order, the oldest first."""
    c = Gateway("xbin")
    c.request("GET", "/api/apps/orders/orders?limit=1000", headers={"Authorization": "Bearer " + os.environ["XBIN_TOKEN"]})
    r = c.getresponse()
    body = r.read()
    c.close()
    if r.status != 200:
        raise RuntimeError("orders answered %d: %s" % (r.status, body[:200].decode()))
    return sorted(json.loads(body)["orders"], key=lambda o: int(o["id"]))


def summary():
    all_ = orders()
    by = {}
    for o in all_:
        c = by.setdefault(o["customer"], {"customer": o["customer"], "orders": 0, "cents": 0})
        c["orders"] += 1
        c["cents"] += o["cents"]
    return {
        "orders": len(all_),
        "cents": sum(o["cents"] for o in all_),
        "latest": max((int(o["id"]) for o in all_), default=0),
        "customers": sorted(by.values(), key=lambda c: -c["cents"]),
    }


def new(since):
    return {"orders": [{"id": o["id"], "customer": o["customer"], "cents": o["cents"]} for o in orders() if int(o["id"]) > since]}


def table():
    out = io.StringIO()
    w = csv.writer(out, lineterminator="\n")
    w.writerow(["order", "customer", "cents", "status"])
    for o in orders():
        w.writerow(["%d" % o["id"], o["customer"], o["cents"], o["status"]])
    return out.getvalue()


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        url = urlparse(self.path)
        q = parse_qs(url.query)
        status, kind = 200, "application/json"
        try:
            if url.path == "/summary":
                body = json.dumps(summary())
            elif url.path == "/new":
                body = json.dumps(new(int(q.get("since", ["0"])[0])))
            elif url.path == "/orders.csv":
                body, kind = table(), "text/csv"
            else:
                status, body = 404, json.dumps({"error": "no such report"})
        except ValueError as e:
            status, body = 400, json.dumps({"error": str(e)})
        except Exception as e:  # the Orders tile, mostly
            status, body = 502, json.dumps({"error": str(e)})
        data = body.encode()
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


class Server(ThreadingMixIn, UnixStreamServer):
    request_queue_size = 128

    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)


srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
srv.server_close()
