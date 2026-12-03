package redisrl

// Each script keeps one limiter in KEYS[1] and mirrors the core algorithm of
// the same name. ARGV[1] and ARGV[2] are the algorithm's parameters, ARGV[3]
// is n and ARGV[4] the mode: 0 reports, 1 admits n requests or none, 2
// reserves n. Times are microseconds of the Redis clock, so every instance
// shares one clock. Redis truncates Lua numbers in replies, so the reply is
// integers: allowed, remaining, retry after, reset after and wait.
//
// A key expires when the limiter would be back in its initial state, the way
// LimiterMap drops idle limiters.

// tokenBucketScript: ARGV[1] tokens per second, ARGV[2] burst. The key is a
// hash of the tokens left and the time they were counted.
const tokenBucketScript = `
local rate, burst, n, mode = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3]), ARGV[4]
local t = redis.call('TIME')
local now = t[1] * 1000000 + t[2]
local b = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(b[1]) or burst
local ts = tonumber(b[2]) or now
tokens = math.min(burst, tokens + math.max(now - ts, 0) * rate / 1000000)

local allowed, wait = 0, 0
if mode == '1' and tokens >= n then
  tokens, allowed = tokens - n, 1
elseif mode == '2' then
  if tokens < n then wait = math.ceil((n - tokens) / rate * 1000000) end
  tokens, allowed = tokens - n, 1
end

local function refill(need)
  if need <= 0 then return 0 end
  return math.ceil(need / rate * 1000000)
end
local reset = refill(burst - tokens)
if allowed == 1 then
  if reset == 0 then
    redis.call('DEL', KEYS[1])
  else
    redis.call('HSET', KEYS[1], 'tokens', string.format('%.17g', tokens), 'ts', string.format('%.0f', now))
    redis.call('PEXPIRE', KEYS[1], math.ceil(reset / 1000))
  end
end
return {allowed, math.max(math.floor(tokens), 0), refill(1 - tokens), reset, wait}
`

// leakyBucketScript: ARGV[1] microseconds between two leaks, ARGV[2]
// capacity. The key is a hash of the queued requests and the last leak.
const leakyBucketScript = `
local interval, capacity, n, mode = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3]), ARGV[4]
local t = redis.call('TIME')
local now = t[1] * 1000000 + t[2]
local b = redis.call('HMGET', KEYS[1], 'queued', 'last')
local queued = tonumber(b[1]) or 0
local last = tonumber(b[2]) or now
local leaks = math.floor(math.max(now - last, 0) / interval)
if leaks > 0 then
  queued, last = math.max(queued - leaks, 0), last + leaks * interval
end

local allowed, wait = 0, 0
if mode == '1' and queued + n <= capacity then
  queued, allowed = queued + n, 1
elseif mode == '2' then
  local ahead = queued + n - capacity
  if ahead > 0 then wait = math.ceil(last + ahead * interval - now) end
  queued, allowed = queued + n, 1
end

local function leak(k)
  if k <= 0 then return 0 end
  return math.ceil(last + k * interval - now)
end
local reset = leak(queued)
if allowed == 1 then
  if queued == 0 then
    redis.call('DEL', KEYS[1])
  else
    redis.call('HSET', KEYS[1], 'queued', queued, 'last', string.format('%.17g', last))
    redis.call('PEXPIRE', KEYS[1], math.ceil(reset / 1000))
  end
end
return {allowed, math.max(capacity - queued, 0), leak(queued - capacity + 1), reset, wait}
`

// slidingWindowScript: ARGV[1] window in microseconds, ARGV[2] requests per
// window. The key is a list of admission times, oldest first; reservations
// are never before the last entry, so it stays sorted.
const slidingWindowScript = `
local window, limit, n, mode = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3]), ARGV[4]
local t = redis.call('TIME')
local now = t[1] * 1000000 + t[2]
while true do
  local head = redis.call('LINDEX', KEYS[1], 0)
  if not head or tonumber(head) > now - window then break end
  redis.call('LPOP', KEYS[1])
end
local len = redis.call('LLEN', KEYS[1])

local function push(at)
  for i = 1, n do redis.call('RPUSH', KEYS[1], string.format('%.0f', at)) end
  len = len + n
end
local function expiry(k)
  if k <= 0 then return 0 end
  return tonumber(redis.call('LINDEX', KEYS[1], k - 1)) + window - now
end

local allowed, wait = 0, 0
if mode == '1' and len + n <= limit then
  push(now)
  allowed = 1
elseif mode == '2' then
  wait = expiry(len + n - limit)
  push(now + wait)
  allowed = 1
end

local reset = expiry(len)
if allowed == 1 and reset > 0 then
  redis.call('PEXPIRE', KEYS[1], math.ceil(reset / 1000))
end
return {allowed, math.max(limit - len, 0), expiry(len - limit + 1), reset, wait}
`
