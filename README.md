# Chirpy API

A small REST API written in Go for creating and managing users and short text posts called **chirps**. It uses PostgreSQL for persistence and JWT-based authentication.

## Features

- User registration and account updates
- Login with password verification
- JWT access tokens and refresh-token rotation
- Create, list, retrieve, and delete chirps
- Optional chirp filtering by author and sorting by creation date
- User upgrade webhook integration
- Health/readiness endpoint
- Static file serving and request-hit metrics

## Tech stack

- Go
- PostgreSQL
- `net/http`
- [sqlc](https://sqlc.dev/) generated database package
- JWT and password helpers in the project's internal `auth` package

## Requirements

- Go (use the version specified by the repository's `go.mod`)
- PostgreSQL
- The project's database schema and generated `internal/database` package

## Configuration

The server loads environment variables from a `.env` file when one is present. Configure:

| Variable | Purpose |
| --- | --- |
| `DB_URL` | PostgreSQL connection string |
| `JWT_SECRET` | Secret used to sign and validate access tokens |
| `PLATFORM` | Set to `dev` to enable the development-only reset endpoint |
| `POLKA_KEY` | API key used to authenticate Polka webhook requests |

Example `.env` (replace the placeholder values):

```dotenv
DB_URL=postgres://username:password@localhost:5432/chirpy?sslmode=disable
JWT_SECRET=replace-with-a-long-random-secret
PLATFORM=dev
POLKA_KEY=replace-with-your-polka-api-key
```

Do not commit real credentials or secrets to version control.

## Run locally

1. Clone the repository:

   ```bash
   git clone https://github.com/<your-username>/<your-repository>.git
   cd <your-repository>
   ```

2. Create a PostgreSQL database and configure its connection string in `.env`.

3. Apply the database schema/migrations required by the repository. The API expects the generated queries and schema in `internal/database`.

4. Install dependencies and start the server:

   ```bash
   go mod download
   go run .
   ```

The HTTP server listens on port **8080**.

## API

All API request and response bodies use JSON unless otherwise noted. Protected endpoints expect an access token in the header:

```http
Authorization: Bearer <access-token>
```

### Health and administration

| Method | Endpoint | Description |
| --- | --- | --- |
| `GET` | `/api/healthz` | Readiness check; returns `OK` |
| `GET` | `/admin/metrics` | HTML page showing the number of file-server requests |
| `POST` | `/admin/reset` | Resets the hit counter and deletes users; available only when `PLATFORM=dev` |

### Users and authentication

| Method | Endpoint | Authentication | Description |
| --- | --- | --- | --- |
| `POST` | `/api/users` | No | Register a user |
| `POST` | `/api/login` | No | Log in and receive access and refresh tokens |
| `PUT` | `/api/users` | Bearer access token | Update the authenticated user's email and password |
| `POST` | `/api/refresh` | Bearer refresh token | Issue a new access token |
| `POST` | `/api/revoke` | Bearer refresh token | Revoke a refresh token |

#### Register a user

`POST /api/users`

```json
{
  "email": "reader@example.com",
  "password": "your-password"
}
```

#### Log in

`POST /api/login`

```json
{
  "email": "reader@example.com",
  "password": "your-password",
  "expires_in_seconds": 3600
}
```

`expires_in_seconds` is optional. If omitted, zero, or greater than one hour, the server uses a one-hour access-token lifetime.

A successful login returns user details together with `token` and `refresh_token`.

#### Update the authenticated user

`PUT /api/users`

Requires an access token.

```json
{
  "email": "new-address@example.com",
  "password": "new-password"
}
```

#### Refresh an access token

`POST /api/refresh`

Send the refresh token as a bearer token. A successful response contains:

```json
{
  "token": "<new-access-token>"
}
```

#### Revoke a refresh token

`POST /api/revoke`

Send the refresh token as a bearer token.

### Chirps

| Method | Endpoint | Authentication | Description |
| --- | --- | --- | --- |
| `POST` | `/api/chirps` | Bearer access token | Create a chirp |
| `GET` | `/api/chirps` | No | List chirps |
| `GET` | `/api/chirps/{chirpID}` | No | Retrieve one chirp |
| `DELETE` | `/api/chirps/{chirpID}` | Bearer access token | Delete a chirp owned by the authenticated user |

#### Create a chirp

`POST /api/chirps`

```json
{
  "body": "Hello from Chirpy!"
}
```

Chirp bodies are limited to **140 characters**. The authenticated user's ID is associated with the new chirp.

#### List chirps

`GET /api/chirps`

Optional query parameters:

- `author_id`: UUID of the user whose chirps should be returned.
- `sort`: set to `desc` to sort by creation time, newest first. The default ordering is the database query's ordering.

Examples:

```http
GET /api/chirps
GET /api/chirps?author_id=<user-uuid>
GET /api/chirps?sort=desc
GET /api/chirps?author_id=<user-uuid>&sort=desc
```

#### Retrieve a chirp

`GET /api/chirps/{chirpID}`

Replace `{chirpID}` with the chirp's UUID.

#### Delete a chirp

`DELETE /api/chirps/{chirpID}`

Requires an access token. A user can delete only a chirp that belongs to them.

### Polka webhook

| Method | Endpoint | Description |
| --- | --- | --- |
| `POST` | `/api/polka/webhooks` | Processes user-upgrade events |

The webhook must include the API key in the `Authorization` header using the format expected by the project's `auth.GetAPIKey` helper. The request body has this shape:

```json
{
  "event": "user.upgraded",
  "data": {
    "user_id": "<user-uuid>"
  }
}
```

The `user.upgraded` event upgrades the specified user. Other event types are acknowledged without an upgrade.

## Project structure

The server entry point is `main.go`. It wires together the HTTP routes, configuration, middleware, and handlers. The application also relies on these internal packages:

- `internal/auth` — password hashing, JWT handling, refresh-token generation, and API-key parsing
- `internal/database` — PostgreSQL queries and generated database types

## Notes

- The development reset endpoint is destructive: it resets the hit counter and deletes users. Keep `PLATFORM` set appropriately outside local development.
- Keep `.env` and all production secrets out of Git.
- Database schema setup and migration commands depend on the other files in the repository and are not defined in `main.go`.

