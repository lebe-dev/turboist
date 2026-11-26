# Upgrading Turboist

Before upgrading, stop the container and back up the database directory. The example assumes the paths in the supplied `docker-compose.yml`; adjust them if you changed the volume or `DATA_PATH`.

```sh
docker compose down
cp -a data data.backup
```

Set the new `tinyops/turboist` image tag in `docker-compose.yml`, then run:

```sh
docker compose pull
docker compose up -d
```

Pending database migrations run on startup. To roll back after a schema change, stop the container, restore the complete database directory from the pre-upgrade backup, set the previous image tag, and start the container. Restoring a backup replaces all data added since that backup.
