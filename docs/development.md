# Development

You need Go 1.23+ and Node 20+.

```bash
# terminal 1: the server, on port 8080
cd server
cp .env.example .env   # set APP_PASSWORD, and any keys you want
go run ./cmd/gamedb

# terminal 2: the web app, which passes /v1 on to the server
cd web
npm install
npm run dev
```

Open http://localhost:5173. Environment variables win over `.env`.

To run your changes in Docker, use `docker compose up --build`. For the iPhone app, see [iPhone app](iphone.md).

## Tests

```bash
make test                  # the server's tests
make test-stress           # many edits, devices, and imports at once
STRESS=1 make test-stress  # 10× volume
```

Pull requests run the server's tests and build its image when `server/` or `web/` changes, and run the iPhone app's tests when `ios/` changes.

## Where things are

| Folder | What is in it |
|---|---|
| `server/` | The Go server and its API |
| `web/` | The web app (React and TypeScript), which the server hosts |
| `ios/` | The iPhone app (SwiftUI) |
| `schema/` | The database schema |
| `openapi.yaml` | The API |

The project used to be called `game-db`. The Go module, the `gamedb` command, the Xcode project, the app's bundle ID, and the database files keep the old name. Changing the bundle ID or the database file names would cut the app and server off from their existing data.

[plan.md](../plan.md) has the design: sync, sign-in, the data model, and what is next.
