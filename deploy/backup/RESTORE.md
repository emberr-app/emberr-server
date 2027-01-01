# Restoring a database backup

Every night at 02:30 UTC the server stores a locked copy of its database in the backup bucket. This guide turns one of those files into a working database.

## Practice restores: read this first

The server starts its background jobs as soon as it runs. They delete files from the files bucket and email people whose trial has ended. A practice server on an old database would do that to real files and real people.

For a practice restore:

- never point the server at the real files bucket. Use an empty or copied bucket;
- never use the real email settings. Use a test mail server such as Mailpit;
- load the backup into a separate database, never over the real one.

## What you need

- **The secret age key** (`AGE-SECRET-KEY-PQ-1...`) that belongs to the public key in `EMBERR_BACKUP_PUBLIC_KEY`. Without it no backup can be opened. Keep it off the server, also during a restore.
- **age 1.3 or newer**, and the PostgreSQL 17 tools `createdb`, `pg_restore` and `psql`.
- **Your own access to the backup bucket.** The server's access should only allow adding backups.
- **The server's other secrets, the same ones as before:** `EMBERR_KEY_ENCRYPTION` and `EMBERR_KEY_HASH`. With other keys, no account can be found by its email and no email can be sent. Keep `EMBERR_KEY_FAKE_SALT` the same too.
- **The files bucket.** The database only says which files exist. The notes and media are in the bucket, and these backups don't include it.

## Steps

Do steps 1 and 2 on your own computer. Replace the words in capitals.

1. **Download the newest backup.** The names start with the date and time in UTC, so the last one in the list is the newest.

   ```sh
   aws s3 ls s3://BACKUP_BUCKET/
   aws s3 cp s3://BACKUP_BUCKET/BACKUP_NAME.dump.age .
   ```

2. **Unlock it.** The unlocked file holds the whole database, so keep it private.

   ```sh
   age --decrypt --identity SECRET_KEY_FILE --output emberr.dump BACKUP_NAME.dump.age
   ```

   If age reports an error, don't use the output: take another backup.

3. **For a real restore, stop the old server,** so nothing changes while you work.

4. **Load it into a new, empty database.** Set `PGHOST`, `PGPORT`, `PGUSER` and `PGPASSWORD` for the PostgreSQL 17 server first.

   ```sh
   createdb --template=template0 emberr_restored
   pg_restore --dbname=emberr_restored --no-owner --no-privileges --exit-on-error emberr.dump
   ```

   If it stops with an error, drop `emberr_restored` and start this step again.

5. **Check it.** The first two numbers should look right for that night. The last one must be 0.

   ```sh
   psql --dbname=emberr_restored --command="SELECT (SELECT count(*) FROM accounts) AS accounts, (SELECT count(*) FROM items) AS items, (SELECT count(*) FROM sessions) AS sessions"
   ```

6. **Start the server on it.** Set `EMBERR_DB_NAME=emberr_restored` and start the server. Use the same server version as the backup or a newer one: it updates the tables by itself.

7. **Delete the unlocked file** `emberr.dump`.

## Everyone has to sign in again

Backups leave out who was signed in, so after a restore every device is signed out. Notes on the devices stay.

This is on purpose. The restored server is older than what the devices remember. A device that stayed signed in would think its newer notes are already saved and would not send them. Signing in again makes it compare everything and send its newer notes.

Someone who changed their password after that night needs the **old** password, or their recovery words. Someone who changed their email address after that night signs in with the old address.

## What a restore can't bring back

- **Changes made after that night,** unless a device that has them signs in again.
- **Accounts created after that night.** Those people have to sign up again.
- **Files the server has deleted since then.** A replaced or deleted note's file is kept for 7 days, so an older backup can point at files that are gone. Files of deleted accounts and ended trials are removed within minutes.
- **Plan changes made after that night.** Make them again.

**Accounts deleted after that night come back,** without their files. They must be deleted again, because their owners asked for it. The server keeps no list of deleted accounts.

Backups also leave out email codes and request limits, so codes sent before the restore no longer work.
