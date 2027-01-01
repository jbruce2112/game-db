# Running the server

- [Updating](#updating)
- [When a device can't connect](#when-a-device-cant-connect)
- [Backups](#backups)

Everything the server saves is in `./data`, next to `docker-compose.yml`.

## Updating

```bash
docker compose pull
docker compose up -d
```

`./data` and `.env` are kept. Run `git pull` too when `docker-compose.yml` or `.env.example` has changed. Update the server before the iPhone app.

Every change to the server or web app on `main` is tested, built, and published to `ghcr.io/jbruce2112/media-library` for Intel/AMD and ARM. Each build is also tagged with its commit, such as `sha-e739c5c`. To go back to one, put that tag in place of `latest` in `docker-compose.yml`.

The project used to be called `game-db`. The same builds are still published under that name, so a server set up with it keeps updating.

## When a device can't connect

Check the address first. It needs the port, such as `http://192.168.1.50:8080`, or the one you set as `HTTP_PORT`. Names like `my-server.local` often fail on an iPhone, so use the IP address.

Then check that the server answers on the computer it runs on (use your own port):

```bash
curl -sS http://127.0.0.1:8080/health
# expect: {"status":"ok"}

ss -tlnp | grep 8080
# want: 0.0.0.0:8080, not only 127.0.0.1:8080
```

If the port is only on `127.0.0.1`, which is common with rootless Docker, recreate the container:

```bash
docker compose down
docker compose up -d
```

If it still doesn't load from another device, open the port in the firewall:

```bash
sudo ufw allow 8080/tcp
# or: sudo firewall-cmd --add-port=8080/tcp --permanent && sudo firewall-cmd --reload
```

To use it away from home, prefer a private network such as [Tailscale](https://tailscale.com/) over opening the port to the internet.

**SQLite error 14** (`unable to open database file: out of memory`) almost always means that the server can't write to the `data` folder. Check the folder's permissions.

## Backups

The server backs up the library, its settings, and the covers in use once a day, into `./data/backups`. There is nothing to set up. Settings in the web app shows when the last backup was made, or why it failed.

It keeps the newest backup from each of the last 7 days and 4 weeks that have one. A cover that doesn't change is stored once for all of them, so the folder takes about as much room as the covers plus a small file per backup. A backup is skipped if it would leave less than 512 MB free. The LaunchBox index isn't backed up, because the server downloads it again.

**These backups are on the same disk as the library.** To survive a lost disk, copy the folder to another machine now and then, for example from a nightly cron job there:

```bash
rsync -a --delete user@server:/path/to/media-library/data/backups/ ~/media-library-backups/
```

### Restoring one

Run these in the folder with `docker-compose.yml`. Backup names are dates and times in UTC.

```bash
docker compose run --rm app backups                     # list them
docker compose stop
docker compose run --rm app restore 2026-12-29-040512   # a name from the list
docker compose up -d
```

- The current library is saved first, as `before-restore-…`. Restore that name to undo. The last 3 of these are kept.
- The library goes back to that day on the server and, at its next sync, on the phone. Items added since then are removed, but edits the phone hasn't synced yet are kept.
- If the database is missing or damaged, the backup is put in its place and a damaged file is set aside. The phone then uploads the items it has that the backup doesn't.
- On a new machine, copy the backups into `./data/backups` and run the same commands. Then sign in again on each device, because sign-ins aren't kept in backups.
