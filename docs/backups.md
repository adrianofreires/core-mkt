# Backups: keeping the keys, testing, and recovering

*[Em português](./backups.pt-BR.md)*

For whoever already sends the backups to a storage, as the [guide for Portainer](./install-portainer.md#backups) and the [other guide](./install.md) explain. In the second installation, commands start with `./core-mkt run`, except `backup`, `fetch`, and `restore`, which start with `./core-mkt`.

**Losing the private key is serious only when the server is lost too.** While the server works, you make another pair of keys in some minutes and lose no data. That is why the monthly test matters: it finds a lost key while there is still time.

| What was lost | The server works | The server is lost |
| --- | --- | --- |
| Private key (`AGE-SECRET-KEY-1...`) | Nothing. [Change the pair](#when-the-private-key-is-lost). | **Nobody opens the backups of the storage again.** |
| `VAULT_KEYS` | Copy it again from the settings of the server. | The data comes back. The second factors and the passwords of the vault of accounts are gone. |
| Key of the storage | Make another one there, and change the settings. | Make another one there. |
| Account of the storage | Recover it with its e-mail. | Without it, there is nowhere to bring the backup from. |

## Keeping the keys in two places

One place is not enough, because the password manager itself may become unreachable.

1. In the password manager, make **a single item** with the private key and the public one, together, with the date; `VAULT_KEYS`; the other settings of the server; and the e-mail and the recovery codes of the account of the storage.
2. Print the private key and `VAULT_KEYS`, with the date. Check the paper letter by letter, and lock it away outside the office.
3. If someone answers for the agency when you are away, tell them where the paper is.
4. When you change a key, change both places on the same day. Mark the old one as old, with the date, instead of deleting it.

**Never keep the private key on the server, in Portainer, in an e-mail, or in a chat.** Whoever invades the server must not be able to read the backups that already left.

## Testing every month

[`deploy/try-backup`](../deploy/try-backup) brings the latest backup from the storage, opens it, restores it in a database that exists only during the test, and counts what came back. It does not touch the server, and only reads from the storage. Do it once a month, and whenever you change a key.

It needs Docker and about 1 GB of free memory. On your computer, and not on the server:

```bash
curl -fsSLO https://raw.githubusercontent.com/adrianofreires/core-mkt/main/deploy/try-backup
bash try-backup
```

It asks for the `BACKUP_*` settings, the private key, and `VAULT_KEYS`. **Copy the keys from where you keep them, and not from the server:** that is what proves that your copy works. The secret ones do not show while you paste them.

| What it says | What to do |
| --- | --- |
| `CAME BACK` | Compare the numbers with the system, and check that the date in the name of the backup is of today or yesterday. |
| `another pair of keys made it` | The private key is of another pair. Look for the right one, or [change the pair](#when-the-private-key-is-lost). |
| `VAULT_KEYS does not open the secrets` | Your copy is not the one of the server. Copy it again from the settings, in both places. |
| `the storage did not answer` | The address, the bucket, or the key of the storage is wrong. |

If the latest backup is some days old, they stopped leaving the server: look at the log of the operator. The test proves the database, and not the files of the clients, which have [their own copy](./install-portainer.md#6-files).

To test an update, or to open the system with the data of a backup, see [Testing a backup on your computer](./install-portainer.md#testing-a-backup-on-your-computer).

## When the private key is lost

Only while the server works. The backups that are already in the storage stay closed, and leave with its rule of days.

1. In the console of `core-mkt_operator`, run this **only once**, because each time makes a different pair:

   ```bash
   core-mkt backup:key
   ```

2. **Before anything else**, keep the private key and the public one, with the date, in both places.
3. In the settings of the server, change only `BACKUP_PUBLIC_KEY` to the new public key, and update the stack, or run `./core-mkt start` in the other installation. Leave `VAULT_KEYS` alone.
4. Open the console again, because the container is another one, and send a backup:

   ```bash
   core-mkt backup
   ```

5. Run the test above with the new private key. **The change ends only when it says `CAME BACK`.**

## When the server is lost

1. Install the system on another server, with the settings that you kept, as in the guide of your installation. `VAULT_KEYS` and `BACKUP_*` have to be the old ones.
2. List the backups of the storage:

   ```bash
   core-mkt backup:list
   ```

3. Choose the last one **from before the loss**. Look at the date and not only at the order: the new server may already have sent a backup of its empty database.
4. Bring it. The command asks for the private key, and says the name for the next step:

   ```bash
   core-mkt fetch core-mkt-20260131T030000.dump
   ```

5. Restore it, as in [Restoring a backup](./install-portainer.md#restoring-a-backup).
6. Point the DNS to the new server, sign in, and look for your clients.
