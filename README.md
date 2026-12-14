xlongener
=========

Why shorten links when you can make them longer? xlongener turns a URL into a
256-character link made of `x` and `X`.

Available at: http://xxxxxxxxxxxxxxxxxxxxxxxxx.xxx/

Made by people, deployed by other people

Visit us at https://minecraftia.pt

Running
-------

Requires Go 1.24 or newer.

    go run . -port 4242 -filename zimbabwe.txt

| Flag        | Env var              | Default        | Meaning |
|-------------|----------------------|----------------|---------|
| `-filename` | `XLONGENER_FILENAME` | `zimbabwe.txt` | Data file (created if missing) |
| `-port`     | `PORT`               | `4242`         | TCP port |
| `-listen`   | `XLONGENER_LISTEN`   |                | Full listen address, overrides `-port`: `127.0.0.1:8080` or `unix:/run/xlongener.sock` |
| `-interval` |                      | `0`            | How often to fsync the data file (`1s`, `500ms`, or bare seconds). `0` fsyncs on every write |
| `-v`        |                      | off            | Log every request |

Or with Docker:

    docker build -t xlongener .
    docker run -p 4242:4242 -v xlongener-data:/data xlongener

HTTP API
--------

* `GET /create?url=...` or `POST /create` (form field `url`): returns the key
  as plain text. `400` for anything that is not an http(s) URL.
* `GET /{key}`: `302` redirect to the stored URL, or `404`.
* `GET /healthz`: liveness check.
* Everything else is served from `public/`, which is embedded in the binary.

Storage
-------

Links live in memory and in an append-only log (one `key,url` line per link,
the same format older versions used, so existing data files load as-is). Each
new link is appended before `/create` responds, so restarting or crashing the
process loses nothing; with `-interval` set, a machine crash can lose up to
that much. A record cut short by a crash is dropped on the next start.

Development
-----------

    go test -race ./...
