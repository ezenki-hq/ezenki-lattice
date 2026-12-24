# All-modules example

From the repository root, start the Go application and PostgreSQL:

```sh
docker compose up --build
```

Open [http://localhost:8080/admin/](http://localhost:8080/admin/) and sign in as `admin@example.test` with password `admin12345`. These baked-in credentials and signing keys are local testing defaults. Data and the administrator account persist in PostgreSQL. Changing the Compose password does not replace an account already created. Stop the app with `docker compose down`; reset all example data with the destructive `docker compose down -v`.

The overview links to administrator management, the Data Explorer, and Health Checks. The Explorer exposes a seeded welcome Note and completed scheduled Task runs. Schedule publishes a task every ten seconds, Task stores its result in PostgreSQL, and Event logs its completion. Check all registered modules with `curl http://localhost:8080/health`; check one with `curl http://localhost:8080/health/data`. App logs are available with `docker compose logs -f app`.

| Module | Example behavior |
| --- | --- |
| Core | Setup, dependency resolution, initialization, shutdown |
| Data | PostgreSQL model registration and migrations |
| HTTP | Shared local listener |
| Task | Persistent scheduled work and execution |
| Schedule | Ten-second task publication |
| Event | Task completion event and log listener |
| Admin | Initial Super Admin and authentication |
| Dashboard | Authenticated admin portal and account management |
| Data Dashboard | Note and TaskRun explorer |
| Health | On-demand local module checks |
| Health HTTP | Aggregate and individual health endpoints |
| Health Dashboard | Permission-protected health check page |

Run the isolated startup, login, dashboard, health, and persistence smoke test with:

```sh
./examples/all-modules/test-compose.sh
```
