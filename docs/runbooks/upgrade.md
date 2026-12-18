# Upgrading to protocol v2

**Keep the old installation intact until you have tested the new one.** Save edits in every browser tab, finish or cancel jobs, then stop the server. Keep the previous binary or image digest, configuration, media, database directory (including any `-wal` and `-shm` files) and exports. Store backups privately. Never copy just a live `.db` file, delete SQLite sidecars, or run two servers against the same data.

If you use an external client or reverse proxy, update it before cutover. Protocol v2 replaces v1 without a compatibility layer. JSON requests use `/api/v2/` and media requests use `/media/v2/`. See the [API contract](../../api/api.openapi.yaml).

## Choose the upgrade path

On a working copy of the stopped database, use the SQLite CLI:

```sh
sqlite3 -readonly /backup/copy/videocutlist.db "PRAGMA integrity_check; PRAGMA user_version; SELECT name FROM sqlite_schema WHERE type='table' AND name='goose_db_version';"
```

The first result must be `ok`. Stop on errors or unexpected results.

- **`goose_db_version` present:** follow the [production backup and restore procedure](production.md), including export ownership. Rehearse the new binary or image on a separate restored copy with the same paths and settings, isolated from live exports. Startup runs migrations. Verify readiness, project revisions, preview and an export before switching over.
- **No `goose_db_version`, `user_version` 10:** this is a breaking database change. There is no in-place upgrade. For a trusted VideoCutList database from the previous `main`, use the project transfer below.
- **Other or unknown schema:** keep using the matching version to retrieve your work. If available, export each item's cuts via **Interchange**. CSV is not a full project backup. Do not create version markers by hand.

## Transfer saved projects from the pre-Goose version

This copies project IDs, revisions, dates and documents, including item and cut order, exclusions and export options. It does **not** migrate browser drafts, server settings, credentials, jobs, exports, cache or installation identity. Keep old downloads separately. Reconfigure destinations and check permissions before exporting. Do not use this procedure to merge installations.

1. In a **new private directory** (`umask 077`), make a snapshot of the old database from the stopped backup copy. Use a recent SQLite CLI with JSON and URI support. Record the project count and revisions.

   ```sh
   sqlite3 -readonly /backup/copy/videocutlist.db '.backup legacy.db'
   sqlite3 -readonly legacy.db 'PRAGMA integrity_check; SELECT id, revision FROM projects ORDER BY id;'
   ```

2. Follow the [quick start](../../README.md) with a **new** data directory, cache and export path. Keep the original media root aliases, relative paths and files so the same media IDs resolve. Let the library scan finish, then stop the new server without creating any projects. For containers use separate mounts and run the following as the database owner. Keep the server offline.
3. From the directory containing `legacy.db`, edit the path `/new/data/videocutlist.db` **in the command below** to point to the new, initialized database. Do not replace any files. Run the entire block together. It attaches the snapshot read-only and requires a populated version-10 source with schema-2 documents and an empty project list on the new installation. An error before commit exits the CLI and rolls back the transaction.

   ```sh
   test "$(sqlite3 -readonly legacy.db 'PRAGMA user_version;')" = 10 &&
   sqlite3 -bail 'file:/new/data/videocutlist.db?mode=rw' <<'SQL'
   ATTACH 'file:legacy.db?mode=ro' AS old;
   BEGIN IMMEDIATE;
   CREATE TEMP TABLE require_true (ok INTEGER NOT NULL CHECK (ok = 1));
   INSERT INTO require_true VALUES (
     NOT EXISTS (SELECT 1 FROM old.sqlite_schema WHERE name = 'goose_db_version')
     AND EXISTS (SELECT 1 FROM old.projects)
     AND NOT EXISTS (SELECT 1 FROM old.projects WHERE json_extract(document_json, '$.schemaVersion') IS NOT 2)
     AND EXISTS (SELECT 1 FROM main.goose_db_version)
     AND EXISTS (SELECT 1 FROM main.installation_identity)
     AND NOT EXISTS (SELECT 1 FROM main.projects)
   );
   INSERT INTO main.projects (id, revision, document_json, created_at, updated_at)
     SELECT id, revision, document_json, created_at, updated_at FROM old.projects;
   COMMIT;
   PRAGMA main.integrity_check;
   SELECT id, revision FROM main.projects ORDER BY id;
   SQL
   ```

4. Require `ok` and the same IDs and revisions as the snapshot. On any error, keep both originals and investigate on copies. Restart the new server in isolation. Check the library, project names, segment order, exclusions, preview and export settings. Save a test edit and restart to verify persistence. Do not accept live edits until the rehearsal succeeds.

## Rollback

Stop the new server and preserve its entire data directory and exports separately. Start the previous binary or pinned image with the **previous** configuration and untouched previous data, never the upgraded database. Verify the old project revisions before reopening access. Edits made after cutover do not flow back automatically.
