# Admin CLI

The same binary carries the admin commands. Run them as the user that
owns the data folder (the service user), with `DRIVE_DATA_DIR`
pointing at the instance data folder:

```sh
dgxo-drive admin status            # instance summary
dgxo-drive admin setupchecks       # setup and security posture checks
dgxo-drive admin user:list
dgxo-drive admin user:add <username> [--display-name NAME] [--admin] [--quota-gb N]
dgxo-drive admin user:disable <username>
dgxo-drive admin user:enable <username>
dgxo-drive admin user:resetpassword <username>
dgxo-drive admin group:list
dgxo-drive admin group:add <name>
dgxo-drive admin maintenance:info  # health counters
```

`status` and `setupchecks` accept `--json`. Passwords for `user:add`
and `user:resetpassword` come from the `DRIVE_CLI_PASSWORD`
environment variable or an interactive prompt, never from a command
line argument.
