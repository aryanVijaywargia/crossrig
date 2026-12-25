-- name: DeleteActivity :exec
DELETE FROM activity WHERE session = ?;

-- name: AddActivity :exec
-- What the steps of a session and its subagents that count in it did in each quarter of an hour.
INSERT INTO activity
SELECT sources.session, steps.started_at / 900000000, CASE steps.kind WHEN 'LLM' THEN steps.name ELSE '' END, min(steps.started_at),
       sum(steps.input_tokens), sum(steps.cache_write_tokens), sum(steps.cache_read_tokens), sum(steps.output_tokens),
       coalesce(sum(steps.cost_nanos), 0),
       sum(steps.cost_nanos IS NULL AND steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens + steps.output_tokens > 0)
FROM sources
JOIN steps ON steps.source = sources.id
JOIN messages ON messages.id = steps.message
WHERE sources.session = ? AND messages.counted_in IS NULL
GROUP BY 1, 2, 3;

-- name: AddStart :exec
-- A session is also there where it started, with its first prompt.
INSERT OR IGNORE INTO activity
SELECT id, started_at / 900000000, '', started_at, 0, 0, 0, 0, 0, 0 FROM sessions WHERE id = ? AND started_at IS NOT NULL;

-- name: DeleteSpending :exec
DELETE FROM spending WHERE session = ?;

-- name: AddSpending :exec
-- What the tokens of a session and its subagents that count in it were for in each quarter of an hour.
-- An answer without tokens is in none.
INSERT INTO spending
SELECT session, quarter,
       coalesce(sum(CASE WHEN is_main THEN setup_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN setup_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN history_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN history_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN lost_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN lost_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN context - setup_tokens - history_tokens - lost_tokens END), 0),
       coalesce(sum(CASE WHEN is_main THEN coalesce(cost_nanos, 0) - setup_nanos - history_nanos - lost_nanos - output_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN output_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN output_nanos END), 0),
       coalesce(sum(CASE WHEN NOT is_main THEN context + output_tokens END), 0), coalesce(sum(CASE WHEN NOT is_main THEN cost_nanos END), 0),
       coalesce(sum(CASE WHEN is_main AND context > CAST(sqlc.arg(long_context) AS INTEGER) THEN context + output_tokens END), 0),
       coalesce(sum(CASE WHEN is_main AND context > CAST(sqlc.arg(long_context) AS INTEGER) THEN cost_nanos END), 0)
FROM (
    SELECT sources.session, sources.subagent_id = '' AS is_main, steps.started_at / 900000000 AS quarter,
           steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens AS context, steps.output_tokens, steps.cost_nanos,
           steps.setup_tokens, steps.setup_nanos, steps.history_tokens, steps.history_nanos, steps.lost_tokens, steps.lost_nanos, steps.output_nanos
    FROM sources
    JOIN steps ON steps.source = sources.id
    JOIN messages ON messages.id = steps.message
    WHERE sources.session = sqlc.arg(session) AND messages.counted_in IS NULL
      AND steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens + steps.output_tokens > 0
)
GROUP BY session, quarter;

-- name: DeleteWork :exec
DELETE FROM work WHERE session = ?;

-- name: AddWork :exec
INSERT INTO work (session, started_at, ended_at) VALUES (?, ?, ?);

-- name: ListActivity :many
SELECT * FROM activity WHERE quarter >= CAST(sqlc.arg(since) AS INTEGER) AND quarter < CAST(sqlc.arg(before) AS INTEGER)
ORDER BY session, quarter, model;

-- name: SumActivity :many
-- What each of these sessions and its subagents did in a part of a quarter, by the model, which is '' for
-- what is no answer. The columns are as in activity and spending.
SELECT sources.session, CAST(CASE steps.kind WHEN 'LLM' THEN steps.name ELSE '' END AS TEXT) AS model,
       CAST(sum(steps.input_tokens) AS INTEGER) AS input_tokens,
       CAST(sum(steps.cache_write_tokens) AS INTEGER) AS cache_write_tokens,
       CAST(sum(steps.cache_read_tokens) AS INTEGER) AS cache_read_tokens,
       CAST(sum(steps.output_tokens) AS INTEGER) AS output_tokens,
       CAST(coalesce(sum(steps.cost_nanos), 0) AS INTEGER) AS cost_nanos,
       CAST(coalesce(sum(steps.cost_nanos IS NULL AND steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens
           + steps.output_tokens > 0), 0) AS INTEGER) AS unpriced_answers,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.setup_tokens END), 0) AS INTEGER) AS setup_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.setup_nanos END), 0) AS INTEGER) AS setup_nanos,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.history_tokens END), 0) AS INTEGER) AS history_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.history_nanos END), 0) AS INTEGER) AS history_nanos,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.lost_tokens END), 0) AS INTEGER) AS lost_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.lost_nanos END), 0) AS INTEGER) AS lost_nanos,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens
           - steps.setup_tokens - steps.history_tokens - steps.lost_tokens END), 0) AS INTEGER) AS fresh_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN coalesce(steps.cost_nanos, 0)
           - steps.setup_nanos - steps.history_nanos - steps.lost_nanos - steps.output_nanos END), 0) AS INTEGER) AS fresh_nanos,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.output_tokens END), 0) AS INTEGER) AS main_output_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' THEN steps.output_nanos END), 0) AS INTEGER) AS main_output_nanos,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id <> ''
           THEN steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens + steps.output_tokens END), 0) AS INTEGER) AS subagent_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id <> '' THEN steps.cost_nanos END), 0) AS INTEGER) AS subagent_nanos,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' AND steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens > CAST(sqlc.arg(long_context) AS INTEGER)
           THEN steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens + steps.output_tokens END), 0) AS INTEGER) AS long_tokens,
       CAST(coalesce(sum(CASE WHEN sources.subagent_id = '' AND steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens > CAST(sqlc.arg(long_context) AS INTEGER)
           THEN steps.cost_nanos END), 0) AS INTEGER) AS long_nanos
FROM sources
JOIN steps ON steps.source = sources.id
JOIN messages ON messages.id = steps.message
WHERE messages.counted_in IS NULL
  AND steps.started_at >= CAST(sqlc.arg(since) AS INTEGER) AND steps.started_at < CAST(sqlc.arg(before) AS INTEGER)
  -- The list comes last: sqlc gives the parameters after one wrong numbers.
  AND sources.session IN (sqlc.slice(sessions))
GROUP BY sources.session, model
ORDER BY sources.session, model;

-- name: ListSpending :many
SELECT * FROM spending WHERE quarter >= CAST(sqlc.arg(since) AS INTEGER) AND quarter < CAST(sqlc.arg(before) AS INTEGER);

-- name: ListWork :many
-- When the main agent of each session worked, in a period.
SELECT * FROM work WHERE ended_at > CAST(sqlc.arg(since) AS INTEGER) AND started_at < CAST(sqlc.arg(before) AS INTEGER)
ORDER BY session, started_at;

-- name: ListFirstUses :many
-- When each session first got an answer of each model.
SELECT session, model, CAST(min(first_at) AS INTEGER) AS first_at FROM activity WHERE model <> '' GROUP BY session, model;

-- name: ListSessionsOfModel :many
SELECT DISTINCT session FROM activity
WHERE model = sqlc.arg(model) AND quarter >= CAST(sqlc.arg(since) AS INTEGER) AND quarter < CAST(sqlc.arg(before) AS INTEGER);

-- name: ListSessionTotals :many
-- As ListSessionRows without a title and a branch, because the texts are large.
SELECT sqlc.embed(sessions),
       project.id AS project_id, project.name AS project_name, project.path AS project_path, project.temporary AS project_temporary,
       repositories.name AS folder_name, repositories.path AS folder_path
FROM sessions
LEFT JOIN repositories ON repositories.id = sessions.repository
LEFT JOIN repositories AS project ON project.id = repositories.project
WHERE sessions.last_activity_at IS NOT NULL
ORDER BY sessions.last_activity_at DESC, sessions.public_id;
