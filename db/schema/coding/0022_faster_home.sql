-- What Home needs beside activity, so that it reads these small tables and not all steps. Like the totals
-- they are computed again after each change (internal/coding/owner.go).

-- What the tokens of each session were for in each quarter of an hour. Quarters are as in activity, and
-- the parts are as in steps. Together, without long, they are all tokens and all known costs.
CREATE TABLE spending (
    session         INTEGER NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    quarter         INTEGER NOT NULL,
    -- Of the main agent.
    setup_tokens    INTEGER NOT NULL,
    setup_nanos     INTEGER NOT NULL,
    history_tokens  INTEGER NOT NULL,
    history_nanos   INTEGER NOT NULL,
    lost_tokens     INTEGER NOT NULL,
    lost_nanos      INTEGER NOT NULL,
    -- New text: what no other part has.
    fresh_tokens    INTEGER NOT NULL,
    fresh_nanos     INTEGER NOT NULL,
    output_tokens   INTEGER NOT NULL,
    output_nanos    INTEGER NOT NULL,
    -- All of the subagents.
    subagent_tokens INTEGER NOT NULL,
    subagent_nanos  INTEGER NOT NULL,
    -- The answers of the main agent that read more than 200,000 tokens. They are in the others too.
    long_tokens     INTEGER NOT NULL,
    long_nanos      INTEGER NOT NULL,
    PRIMARY KEY (session, quarter)
) STRICT, WITHOUT ROWID;

-- When the main agent of each session worked. The times of one session do not overlap, and add up to its
-- length_us.
CREATE TABLE work (
    session    INTEGER NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    ended_at   INTEGER NOT NULL CHECK (ended_at > started_at),
    PRIMARY KEY (session, started_at)
) STRICT, WITHOUT ROWID;

-- The same as AddSpending in db/queries/activity.sql, for all sessions.
INSERT INTO spending
SELECT session, quarter,
       coalesce(sum(CASE WHEN is_main THEN setup_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN setup_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN history_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN history_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN lost_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN lost_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN context - setup_tokens - history_tokens - lost_tokens END), 0),
       coalesce(sum(CASE WHEN is_main THEN coalesce(cost_nanos, 0) - setup_nanos - history_nanos - lost_nanos - output_nanos END), 0),
       coalesce(sum(CASE WHEN is_main THEN output_tokens END), 0), coalesce(sum(CASE WHEN is_main THEN output_nanos END), 0),
       coalesce(sum(CASE WHEN NOT is_main THEN context + output_tokens END), 0), coalesce(sum(CASE WHEN NOT is_main THEN cost_nanos END), 0),
       coalesce(sum(CASE WHEN is_main AND context > 200000 THEN context + output_tokens END), 0),
       coalesce(sum(CASE WHEN is_main AND context > 200000 THEN cost_nanos END), 0)
FROM (
    SELECT sources.session, sources.subagent_id = '' AS is_main, steps.started_at / 900000000 AS quarter,
           steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens AS context, steps.output_tokens, steps.cost_nanos,
           steps.setup_tokens, steps.setup_nanos, steps.history_tokens, steps.history_nanos, steps.lost_tokens, steps.lost_nanos, steps.output_nanos
    FROM sources
    JOIN steps ON steps.source = sources.id
    JOIN messages ON messages.id = steps.message
    WHERE messages.counted_in IS NULL AND steps.input_tokens + steps.cache_write_tokens + steps.cache_read_tokens + steps.output_tokens > 0
)
GROUP BY session, quarter;

-- The same as workIn in internal/coding/work.go, for all sessions. Requests that overlap are one. In each a
-- pause counts for at most 5 minutes (300000000), and a step from up to 6 minutes before it can still run in it.
INSERT INTO work
WITH asked AS (
    SELECT sources.session, requests.started_at, requests.ended_at
    FROM sources
    JOIN requests ON requests.source = sources.id
    JOIN messages ON messages.id = requests.message
    WHERE sources.subagent_id = '' AND messages.counted_in IS NULL
), marked AS (
    SELECT session, started_at, ended_at,
           started_at >= coalesce(max(ended_at) OVER (PARTITION BY session ORDER BY started_at, ended_at
               ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), started_at) AS is_first
    FROM asked
), numbered AS (
    SELECT session, started_at, ended_at, sum(is_first) OVER (PARTITION BY session ORDER BY started_at, ended_at ROWS UNBOUNDED PRECEDING) AS number
    FROM marked
), joined AS (
    SELECT session, number, min(started_at) AS started_at, max(ended_at) AS ended_at FROM numbered GROUP BY session, number
), did AS (
    SELECT sources.session, min(steps.started_at) AS started_at,
           max(min(steps.started_at + 300000000,
               CASE WHEN steps.mark IN ('denied', 'hook_blocked') OR steps.name IN ('AskUserQuestion', 'ExitPlanMode', 'request_user_input')
                    THEN steps.started_at ELSE coalesce(steps.ended_at, steps.started_at) END)) AS ended_at
    FROM sources
    JOIN steps ON steps.source = sources.id
    JOIN messages ON messages.id = steps.message
    WHERE messages.counted_in IS NULL
    GROUP BY sources.session, steps.started_at / 60000000
), steps_in AS (
    SELECT joined.session, joined.number, joined.started_at AS asked_at, joined.ended_at AS over_at, did.started_at,
           max(joined.started_at, coalesce(max(did.ended_at) OVER (PARTITION BY joined.session, joined.number ORDER BY did.started_at
               ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), joined.started_at)) + 300000000 AS pause_ends_at,
           max(joined.started_at, coalesce(max(did.ended_at) OVER (PARTITION BY joined.session, joined.number), joined.started_at)) + 300000000 AS last_ends_at
    FROM joined
    LEFT JOIN did ON did.session = joined.session AND did.started_at >= joined.started_at - 360000000 AND did.started_at < joined.ended_at
), begun AS (
    -- Each request begins one, and so does each step after a longer pause, where the one before it ended.
    SELECT session, number, asked_at AS started_at, NULL AS before_ends_at, min(over_at, last_ends_at) AS last_ends_at
    FROM steps_in GROUP BY session, number
    UNION ALL
    SELECT session, number, started_at, pause_ends_at, min(over_at, last_ends_at) FROM steps_in WHERE started_at > pause_ends_at
), ended AS (
    SELECT session, started_at,
           coalesce(lead(before_ends_at) OVER (PARTITION BY session, number ORDER BY started_at), last_ends_at) AS ended_at
    FROM begun
)
SELECT session, started_at, ended_at FROM ended WHERE started_at < ended_at;
