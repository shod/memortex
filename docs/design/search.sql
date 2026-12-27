-- =====================================================================
--  Search for the MCP tool search(query): BM25 + a freshness factor
--  Parameters:
--    :match      FTS5 expression; the daemon builds it from the user query:
--                "errors of the club bot" -> 'error* OR club* OR bot*'
--    :namespace  'personal' (the work namespace will be added later)
--    :half_life  half-life in days (settings.search.half_life_days = 120)
--    :candidates how many candidates to take from BM25 (50)
--    :top_k      how many to return to the agent (8)
--
--  bm25() in SQLite returns a NEGATIVE number (lower = better), hence -bm25.
--  Column weights: title 5, keywords 4, questions 3, summary 2, atoms_text 1.
--  pow() needs SQLite with math functions (available in modernc.org/sqlite and in CLI >= 3.35);
--  if not, the same freshness calculation is done in Go over the :candidates rows.
-- =====================================================================
WITH hits AS (
    SELECT c.id,
           -bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0) AS bm25_score
    FROM cards_fts
    JOIN cards c ON c.id = cards_fts.rowid
    WHERE cards_fts MATCH :match
      AND c.namespace = :namespace
    ORDER BY bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0)
    LIMIT :candidates
)
SELECT c.id,
       c.title,
       c.summary,
       c.card_type,
       p.slug                                  AS project,
       c.occurred_at,
       ROUND(h.bm25_score, 3)                  AS bm25,
       ROUND(julianday('now') - julianday(c.occurred_at), 1) AS age_days,
       ROUND(
         h.bm25_score
         * (1.0 + 0.25 * (c.importance - 1))   -- importance 1..3 → x1.0 / x1.25 / x1.5
         * CASE WHEN c.pinned = 1 THEN 1.0
                ELSE pow(0.5, (julianday('now') - julianday(c.occurred_at)) / :half_life)
           END
       , 3)                                    AS score
FROM hits h
JOIN cards c       ON c.id = h.id
LEFT JOIN projects p ON p.id = c.project_id
ORDER BY score DESC
LIMIT :top_k;
