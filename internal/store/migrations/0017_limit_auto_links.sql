-- Schema version 17: limit the automatic related links (issue #108).
-- Forward-only data step. It changes no table, column or index of the schema; it removes rows.
-- Each card keeps its 30 strongest related/auto links. A pair stays when it is in the top 30
-- of either card, so both rows of a pair stay or go together. Rows with another relation or
-- with origin 'manual' never change. The rank order is the same as in autoLinkSQL: weight DESC,
-- nearest occurred_at, then the other card id DESC.
-- One more rule: a pair of two cards of one outcome item (source kind 'outcome') always stays,
-- whatever its rank. These are the outcome-to-decision links of FR-045.

-- Rank the auto links of each source card. A temporary table with an index lets the DELETE
-- below look up the result by key; a CTE inside the DELETE could be computed again per row.
CREATE TEMP TABLE ranked AS
SELECT l.src_card_id AS s,
       l.dst_card_id AS d,
       ROW_NUMBER() OVER (
           PARTITION BY l.src_card_id
           ORDER BY l.weight DESC,
                    ABS(julianday(dc.occurred_at) - julianday(sc.occurred_at)) ASC,
                    l.dst_card_id DESC
       ) AS rn
FROM card_links l
JOIN cards sc ON sc.id = l.src_card_id
JOIN cards dc ON dc.id = l.dst_card_id
WHERE l.relation = 'related' AND l.origin = 'auto';

-- Pairs to keep, in both directions: a ranked row in the top 30 keeps (s, d) and (d, s).
CREATE TEMP TABLE kept (
    s INTEGER NOT NULL,
    d INTEGER NOT NULL,
    PRIMARY KEY (s, d)
) WITHOUT ROWID;

INSERT OR IGNORE INTO kept(s, d) SELECT s, d FROM ranked WHERE rn <= 30;
INSERT OR IGNORE INTO kept(s, d) SELECT d, s FROM ranked WHERE rn <= 30;

-- Keep the pairs of two cards of one outcome item. These are the outcome-to-decision links that
-- linkOutcomeDecisionsTx writes (FR-045). They have weight 1.0 and no other code writes them
-- again, so a delete here would lose them for good. Cards of one session item get no exception.
INSERT OR IGNORE INTO kept(s, d)
SELECT l.src_card_id, l.dst_card_id
FROM card_links l
JOIN cards sc ON sc.id = l.src_card_id
JOIN cards dc ON dc.id = l.dst_card_id
JOIN items i ON i.id = sc.item_id
JOIN sources so ON so.id = i.source_id
WHERE l.relation = 'related' AND l.origin = 'auto'
  AND sc.item_id = dc.item_id AND so.kind = 'outcome';

DELETE FROM card_links
WHERE relation = 'related'
  AND origin = 'auto'
  AND NOT EXISTS (
      SELECT 1 FROM kept k
      WHERE k.s = card_links.src_card_id AND k.d = card_links.dst_card_id
  );

DROP TABLE kept;
DROP TABLE ranked;
