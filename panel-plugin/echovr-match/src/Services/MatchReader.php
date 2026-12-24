<?php

namespace MarshmallowMia\EchoVrMatch\Services;

use App\Models\Server;
use App\Repositories\Daemon\DaemonFileRepository;
use Illuminate\Contracts\Filesystem\FileNotFoundException;
use Illuminate\Support\Facades\Cache;
use Throwable;

/**
 * Reads what evr-supervisor writes into a server's volume (status.json,
 * match.json, match-history.json) through Wings, so the
 * panel needs no access to the node's disk.
 */
class MatchReader
{
    public const MISSING = 'missing';

    public const UNREACHABLE = 'unreachable';

    public static function isEcho(?Server $server): bool
    {
        if (!$server instanceof Server || !$server->egg) {
            return false;
        }

        $tags = $server->egg->tags ?? [];

        return $server->egg->uuid === config('echovr-match.egg_uuid')
            || (is_array($tags) && in_array(config('echovr-match.egg_tag'), $tags, true));
    }

    /**
     * @return array{data: ?array<string, mixed>, error: ?string}
     */
    public static function file(Server $server, string $name, bool $fresh = false): array
    {
        $key = "echovr-match.$server->uuid.$name";
        if ($fresh) {
            Cache::forget($key);
        }

        return Cache::remember($key, now()->addSeconds((int) config('echovr-match.cache_seconds', 2)), function () use ($server, $name) {
            try {
                $body = (string) app(DaemonFileRepository::class)->setServer($server)->getContent($name, 4 * 1024 * 1024);
                $data = json_decode($body, true);

                return ['data' => is_array($data) ? $data : null, 'error' => is_array($data) ? null : 'unreadable'];
            } catch (FileNotFoundException) {
                return ['data' => null, 'error' => self::MISSING];
            } catch (Throwable $e) {
                report($e);

                return ['data' => null, 'error' => self::UNREACHABLE];
            }
        });
    }

    /** @return array{data: ?array<string, mixed>, error: ?string} */
    public static function match(Server $server): array
    {
        $m = self::file($server, 'match.json');
        if (!empty($m['data']['active']) && !self::inSession(self::status($server)['data'] ?? null, $m['data'])) {
            // Left active by a game that is gone (the supervisor fixes it at its next start).
            $m['data']['active'] = false;
            $m['data']['ended_at'] ??= $m['data']['updated_at'] ?? null;
        }

        return $m;
    }

    /** Whether status.json says the server is in this match's session. */
    public static function inSession(?array $status, array $match): bool
    {
        $state = $status['state'] ?? '';
        if (!in_array($state, ['in_session', 'stopping'], true)) {
            return false;
        }
        $sid = strtolower((string) ($status['session'] ?? ''));

        return $sid === '' || $sid === strtolower((string) ($match['session_id'] ?? ''));
    }

    /** @return array{data: ?array<string, mixed>, error: ?string} */
    public static function status(Server $server): array
    {
        return self::file($server, 'status.json');
    }

    /** @return array<int, array<string, mixed>> */
    public static function history(Server $server): array
    {
        $h = self::file($server, 'match-history.json');

        return $h['data']['matches'] ?? [];
    }
}
