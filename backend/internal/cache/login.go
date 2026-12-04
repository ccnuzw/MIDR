package cache

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type LoginLimiter struct{ Client *redis.Client }

var loginLimit = redis.NewScript(`
local wait = 0
for index, key in ipairs(KEYS) do
    local count = redis.call('INCR', key)
    if count == 1 then redis.call('EXPIRE', key, ARGV[3]) end
    if count > tonumber(ARGV[index]) then
        wait = math.max(wait, redis.call('TTL', key), 1)
    end
end
return wait
`)

func (limiter LoginLimiter) CheckLogin(ctx context.Context, email, source string) (time.Duration, error) {
	keys := []string{fmt.Sprintf("midr:login:source:%x", sha256.Sum256([]byte(source)))}
	if email != "" {
		keys = append(keys, fmt.Sprintf("midr:login:email:%x", sha256.Sum256([]byte(email))))
	}
	seconds, err := loginLimit.Run(ctx, limiter.Client, keys, 40, 8, 900).Int64()
	return time.Duration(seconds) * time.Second, err
}
