<?php

namespace MarshmallowMia\EchoVrMatch\Services;

/** Display names and labels for what match.json holds. */
class Format
{
    public const BLUE = '#3b82f6';

    public const ORANGE = '#f97316';

    /** @var array<string, string> */
    private const GAME_TYPES = [
        'echo_arena' => 'Arena',
        'echo_arena_private' => 'Arena (private)',
        'echo_combat' => 'Combat',
        'echo_combat_private' => 'Combat (private)',
        'social_2.0' => 'Lobby',
        'social_2.0_private' => 'Lobby (private)',
        'social_2.0_npe' => 'Lobby (tutorial)',
    ];

    /** @var array<string, string> */
    private const LEVELS = [
        'mpl_arena_a' => 'Arena',
        'mpl_lobby_b2' => 'Lobby',
        'mpl_combat_dyson' => 'Dyson',
        'mpl_combat_combustion' => 'Combustion',
        'mpl_combat_fission' => 'Fission',
        'mpl_combat_gauss' => 'Surge',
    ];

    public static function isLobby(?array $m): bool
    {
        return str_starts_with(strtolower((string) ($m['game_type'] ?? '')), 'social');
    }

    /** A ping in ms as a Filament-ish color: fine, high, bad. */
    public static function pingColor(?int $ping): string
    {
        return match (true) {
            ($ping ?? 0) >= 150 => '#ef4444',
            ($ping ?? 0) >= 90 => '#eab308',
            default => 'inherit',
        };
    }

    public static function mode(?string $gameType): string
    {
        return $gameType ? (self::GAME_TYPES[strtolower($gameType)] ?? $gameType) : '—';
    }

    public static function level(?string $level): string
    {
        return $level ? (self::LEVELS[strtolower($level)] ?? $level) : '—';
    }

    /** "Arena" or "Combat · Dyson". */
    public static function title(array $m): string
    {
        $mode = self::mode($m['game_type'] ?? null);
        $level = self::level($m['map'] ?? null);

        return ($level === '—' || strcasecmp($level, $mode) === 0) ? $mode : "$mode · $level";
    }

    /** The supervisor's state as a label and a Filament color. */
    public static function state(?string $state): array
    {
        return match ($state) {
            'in_session' => ['In a match', 'success'],
            'registered' => ['Waiting for a match', 'info'],
            'starting' => ['Starting', 'warning'],
            'stopping' => ['Ending match', 'warning'],
            'awaiting_approval' => ['Waiting for its approval', 'warning'],
            'backoff' => ['Restarting after an error', 'danger'],
            'failed' => ['Failed', 'danger'],
            'stopped' => ['Stopped', 'gray'],
            default => ['Unknown', 'gray'],
        };
    }

    public static function duration(int $seconds): string
    {
        $m = intdiv(max($seconds, 0), 60);

        return $m >= 60 ? sprintf('%dh %02dm', intdiv($m, 60), $m % 60) : sprintf('%dm %02ds', $m, $seconds % 60);
    }

    /** A score: goals, or the rounds won on a combat capture map. */
    public static function points(mixed $value): string
    {
        return (string) round((float) ($value ?? 0), 1);
    }

    public static function teamColor(?string $team): string
    {
        return match ($team) {
            'blue' => self::BLUE,
            'orange' => self::ORANGE,
            default => 'inherit',
        };
    }

    public static function time(?string $iso): string
    {
        if (!$iso) {
            return '';
        }
        try {
            return \Illuminate\Support\Carbon::parse($iso)->timezone(config('app.timezone'))->isoFormat('LT');
        } catch (\Throwable) {
            return '';
        }
    }

    public static function when(?string $iso): string
    {
        if (!$iso) {
            return '';
        }
        try {
            return \Illuminate\Support\Carbon::parse($iso)->diffForHumans();
        } catch (\Throwable) {
            return '';
        }
    }
}
