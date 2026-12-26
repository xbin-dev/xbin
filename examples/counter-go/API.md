# examples/counter-go API

A single shared counter. The smallest useful example of the xbin API
contract: roles in the manifest, this file describing the endpoints, and
role-guarded routes in the backend.

## Roles

| Role   | Grants |
|--------|--------|
| reader | Read the counter value |
| writer | Increment the counter |

## Endpoints

### GET /count — role: reader

```json
{"count": 3, "servedTo": "apps/other-app"}
```

`servedTo` echoes the verified caller (`X-XBin-From`).

### POST /count — role: writer

Adds the step and returns the new value.

```json
{"count": 4}
```

### GET /stats — role: reader

What the app's view and card show, under an `ETag` (an unchanged answer to
`If-None-Match` is a `304`): the last eight increments, newest first.

```json
{"count": 4, "step": 1, "goal": 100, "history": [{"at": 1782984600000, "by": "ada", "count": 4}]}
```

### PUT /goal, PUT /step — role: writer

Body `{"value": 50}`: the goal is kept within 1 to 1000, the step within 1 to 10.

### POST /reset — role: writer

Back to 0, the history cleared. `POST /reset/undo` takes the last reset back;
what was counted since is added on top.

Every write calls `xbin.TileChanged`, so the app and every open view reload.

## Use it

```jsonc
// caller's xbin.json
{ "uses": [{ "target": "examples/counter-go", "role": "reader" }] }
```

```go
resp, _ := xbin.Client().Get("http://xbin/api/examples/counter-go/count")
```
