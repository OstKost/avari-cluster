package catalog

import (
	"context"
	"time"
)

type ReceiptSource interface {
	CatalogReceipt(context.Context, string) (string, error)
}

// PullReceipts reconciles locally accepted operations with the current Owner.
func (c *Catalog) PullReceipts(ctx context.Context, interval time.Duration, peers map[string]ReceiptSource, onError func(error)) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var after string
	var through, lastEpoch int64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		owner, epoch, err := c.Current(ctx)
		source := peers[owner]
		if err != nil || owner == c.node || source == nil {
			continue
		}
		if epoch != lastEpoch {
			after = ""
			through = 0
			lastEpoch = epoch
		}
		items, bound, err := c.PendingWindow(ctx, owner, after, through, 16)
		if err != nil {
			if onError != nil {
				onError(err)
			}
			continue
		}
		if len(items) == 0 {
			after = ""
			through = 0
			continue
		}
		through = bound
		for _, item := range items {
			if ctx.Err() != nil {
				return nil
			}
			call, cancel := context.WithTimeout(ctx, 2*time.Second)
			token, err := source.CatalogReceipt(call, item.Operation)
			cancel()
			if err == nil && token != "" {
				err = c.ImportReceipt(ctx, item.Operation, token)
			}
			if err != nil && onError != nil {
				onError(err)
			}
			after = item.Operation
		}
	}
}
