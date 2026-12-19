"""Summarize per-request receipt costs in a New API SQLite usage database."""
import argparse
from decimal import Decimal
from pathlib import Path
import sqlite3

def report(db, channel_ids, quota_per_unit):
    if not channel_ids or min(channel_ids) < 1 or quota_per_unit < 1:
        raise ValueError('Positive channel IDs and quota_per_unit are required')
    placeholders = ','.join('?' for _ in channel_ids)
    rows = db.execute(f"""
        WITH costs AS (
          SELECT user_id, quota, type,
            CASE WHEN json_valid(other) THEN json_extract(other, '$.settlement_source') END AS source,
            CASE WHEN json_valid(other) THEN json_extract(other, '$.metapi_cost_micros') END AS micros
          FROM logs WHERE type IN (2,6) AND channel_id IN ({placeholders})
        )
        SELECT user_id,
          SUM(CASE WHEN source = 'metapi' THEN 1 ELSE 0 END),
          SUM(CASE WHEN source = 'metapi' THEN micros ELSE 0 END),
          SUM(CASE WHEN source = 'metapi' THEN quota ELSE 0 END),
          SUM(CASE WHEN source = 'fallback_zero' THEN 1 ELSE 0 END),
          SUM(CASE WHEN source = 'fallback_missing' THEN 1 ELSE 0 END),
          SUM(CASE WHEN source IN ('fallback_zero','fallback_missing') THEN quota ELSE 0 END),
          SUM(CASE WHEN source IS NULL AND type=2 THEN quota ELSE 0 END),
          SUM(CASE WHEN type=6 THEN quota ELSE 0 END)
        FROM costs GROUP BY user_id ORDER BY user_id
    """, channel_ids)
    def amount(value):
        return format(Decimal(value) / quota_per_unit, '.6f')

    print('用户ID  路由笔数  ΣMetapi成本  路由扣额  零费用笔数  缺失笔数  估价扣额  其他扣额  退款  净扣额')
    count = 0
    for uid, n, micro, q, z, m, f, extra, refund in rows:
        count += 1
        print(uid, n, format(Decimal(micro) / 1000000,'.6f'), amount(q), z, m,
              amount(f), amount(extra), amount(refund), amount(q+f+extra-refund), sep='  ')
    if not count:
        print('当前没有消费或退款记录。')

if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--db', type=Path, required=True)
    parser.add_argument('--channels', type=int, nargs='+', required=True)
    parser.add_argument('--quota-per-unit', type=int, default=500000)
    args = parser.parse_args()
    with sqlite3.connect(args.db.resolve().as_uri()+'?mode=ro',uri=True) as db:
        report(db,args.channels,args.quota_per_unit)
