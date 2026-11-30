package sqlite

import "context"

const worksetPageSize = 128

type worksetItem struct{ key, value string }

func (c *ClientStore) Walk(ctx context.Context, ns string, fn func(string) error) error {
	return c.WalkValues(ctx, ns, func(key, _ string) error { return fn(key) })
}

func (c *ClientStore) WalkValues(ctx context.Context, ns string, fn func(string, string) error) error {
	var after *string
	for {
		page, err := c.readWorksetPage(ctx, ns, after)
		if err != nil {
			return err
		}
		// 读完一页就归还连接，回调可以用同一条连接写入下载计划。
		for _, item := range page {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := fn(item.key, item.value); err != nil {
				return err
			}
		}
		if len(page) < worksetPageSize {
			return nil
		}
		after = &page[len(page)-1].key
	}
}

func (c *ClientStore) readWorksetPage(ctx context.Context, ns string, after *string) ([]worksetItem, error) {
	query := `SELECT key,value FROM workset_keys WHERE namespace=?`
	args := []any{ns}
	if after != nil {
		query += ` AND key>?`
		args = append(args, *after)
	}
	query += ` ORDER BY key LIMIT ?`
	rows, err := c.DB.QueryContext(ctx, query, append(args, worksetPageSize)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := make([]worksetItem, 0, worksetPageSize)
	for rows.Next() {
		var item worksetItem
		if err := rows.Scan(&item.key, &item.value); err != nil {
			return nil, err
		}
		page = append(page, item)
	}
	return page, rows.Err()
}
