package main

import (
	"context"
	"sync"

	"github.com/redis/go-redis/v9"
)

func backupWorld(redisClient *redis.Client) ([]string, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	backup := make(map[string]string)
	iter := redisClient.Scan(ctx, 0, "*", 0).Iterator()

	var (
		wg        sync.WaitGroup
		backupErr error
	)
	wg.add(1)

	go func(ctx context.Context) {
		defer wg.Done()

		for iter.Next(ctx) {
			findKey := iter.Val()

			data, err := redisClient.Dump(ctx, findKey).Result()
			if err != nil {
				backupErr = err
				cancel()
				return
			}

			backup[findKey] = data

			select {
			case <-ctx.Done():
				return
			default:
			}
			if err := iter.Err(); err != nil {
				backupErr = err
				cancel()
			}
		}
	}(ctx)
	wg.Wait()

}
