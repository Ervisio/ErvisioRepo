-- Sign-in locks live in the memory of the server; these queries let the
-- recovery commands of the CLI lift them and give the admins names.

-- name: NotifySignInUnlock :exec
-- Tells the running server to forget the sign-in failures named by payload.
SELECT pg_notify('erepo_signin', sqlc.arg(payload)::text);

-- name: ListenSignInUnlock :exec
LISTEN erepo_signin;

-- name: ListUsernamesByIDs :many
SELECT n.id, n.name AS username FROM namespaces n WHERE n.id = ANY(sqlc.arg(ids)::uuid[]);
