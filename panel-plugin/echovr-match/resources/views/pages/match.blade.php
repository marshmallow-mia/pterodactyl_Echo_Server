@php
    use MarshmallowMia\EchoVrMatch\Services\Format;
    $m = $match['data'] ?? null;
    $active = $m && ($m['active'] ?? false);
    $lobby = Format::isLobby($m);
    [$stateLabel, $stateColor] = Format::state($status['state'] ?? null);
    $cell = 'padding:.35rem .5rem;white-space:nowrap';
    $head = $cell . ';font-size:.75rem;font-weight:600;opacity:.7;text-align:left';
@endphp
<x-filament-panels::page>
    <div wire:poll.{{ $poll }} style="display:flex;flex-direction:column;gap:1.5rem">
        <x-filament::section>
            <div style="display:flex;flex-wrap:wrap;gap:1rem 2rem;align-items:center;justify-content:space-between">
                <div style="display:flex;flex-direction:column;gap:.35rem">
                    <div style="display:flex;gap:.5rem;flex-wrap:wrap">
                        @if ($active)
                            <x-filament::badge color="success" icon="tabler-broadcast">{{ trans('echovr-match::match.live') }}</x-filament::badge>
                        @else
                            <x-filament::badge :color="$stateColor">{{ $stateLabel }}</x-filament::badge>
                        @endif
                    </div>
                    <div style="font-size:1.5rem;font-weight:700">{{ $m ? Format::title($m) : trans('echovr-match::match.no_match') }}</div>
                    @if ($m)
                        <div style="font-size:.8rem;opacity:.7">
                            {{ trans('echovr-match::match.session') }} {{ $m['session_id'] ?? '—' }}
                            · {{ trans('echovr-match::match.started') }} {{ Format::time($m['started_at'] ?? null) }}
                            @if (!$active && !empty($m['ended_at'])) · {{ trans('echovr-match::match.ended') }} {{ Format::when($m['ended_at']) }} @endif
                        </div>
                    @endif
                </div>
                @if ($m && !$lobby)
                    @include('echovr-match::partials.score', ['m' => $m, 'size' => '2.5rem'])
                @elseif ($m && $active)
                    <div style="font-size:1.125rem;font-weight:600">{{ trans('echovr-match::match.players', ['count' => $m['players'] ?? 0]) }}</div>
                @endif
            </div>
            @include('echovr-match::partials.notice')
        </x-filament::section>

        @if ($m && isset($m['blue'], $m['orange']))
            <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,28rem),1fr));gap:1.5rem">
                @include('echovr-match::partials.team', ['side' => 'blue', 'team' => $m['blue'], 'scored' => $m['scored'] ?? false])
                @include('echovr-match::partials.team', ['side' => 'orange', 'team' => $m['orange'], 'scored' => $m['scored'] ?? false])
            </div>
        @endif

        @foreach (['lobby' => 'in_lobby', 'spectators' => 'spectators'] as $key => $title)
            @if (!empty($m[$key]))
                <x-filament::section :heading="trans('echovr-match::match.' . $title)">
                    <div style="font-size:.875rem">{{ collect($m[$key])->pluck('name')->join(', ') }}</div>
                </x-filament::section>
            @endif
        @endforeach

        @if (!empty($m['events']))
            <x-filament::section :heading="trans('echovr-match::match.events')" collapsible>
                <ul style="display:flex;flex-direction:column;gap:.25rem;font-size:.875rem">
                    @foreach ($m['events'] as $e)
                        <li style="display:flex;gap:.75rem" wire:key="ev-{{ $loop->index }}-{{ $e['at'] }}">
                            <span style="opacity:.6;font-variant-numeric:tabular-nums;min-width:4.5rem">{{ Format::time($e['at'] ?? null) }}</span>
                            <span style="opacity:.6;font-variant-numeric:tabular-nums;min-width:5rem">{{ $e['clock'] ?? '' }}</span>
                            <span style="color:{{ Format::teamColor($e['team'] ?? null) }}">{{ $e['text'] }}</span>
                        </li>
                    @endforeach
                </ul>
            </x-filament::section>
        @endif

        @include('echovr-match::partials.health', ['status' => $status])

        <x-filament::section :heading="trans('echovr-match::match.history')" collapsible>
            @if (count($history) === 0)
                <p style="font-size:.875rem;opacity:.6">{{ trans('echovr-match::match.no_history') }}</p>
            @else
                <div style="overflow-x:auto">
                    <table style="width:100%;border-collapse:collapse;font-size:.875rem;font-variant-numeric:tabular-nums">
                        <thead>
                            <tr style="border-bottom:1px solid rgb(127 127 127 / .25)">
                                <th style="{{ $head }}">{{ trans('echovr-match::match.ended') }}</th>
                                <th style="{{ $head }}">{{ trans('echovr-match::match.mode') }}</th>
                                <th style="{{ $head }}">{{ trans('echovr-match::match.duration') }}</th>
                                <th style="{{ $head }}">{{ trans('echovr-match::match.score') }}</th>
                                <th style="{{ $head }}">{{ trans('echovr-match::match.winner') }}</th>
                                <th style="{{ $head }}">{{ trans('echovr-match::match.cols.player') }}</th>
                            </tr>
                        </thead>
                        <tbody>
                            @foreach ($history as $h)
                                <tr style="border-bottom:1px solid rgb(127 127 127 / .12)" wire:key="h-{{ $h['session_id'] }}">
                                    <td style="{{ $cell }}" title="{{ $h['ended_at'] ?? '' }}">{{ Format::when($h['ended_at'] ?? null) }}</td>
                                    <td style="{{ $cell }}">{{ Format::title($h) }}</td>
                                    <td style="{{ $cell }}">{{ Format::duration((int) ($h['duration_s'] ?? 0)) }}</td>
                                    <td style="{{ $cell }}">
                                        {{-- 2.x wrote "source" instead of "scored" --}}
                                        @if (!empty($h['scored']) || ($h['source'] ?? '') === 'session_api')
                                            <span style="color:{{ Format::BLUE }}">{{ Format::points($h['blue_points'] ?? 0) }}</span> :
                                            <span style="color:{{ Format::ORANGE }}">{{ Format::points($h['orange_points'] ?? 0) }}</span>
                                        @else
                                            —
                                        @endif
                                    </td>
                                    <td style="{{ $cell }};color:{{ Format::teamColor($h['winner'] ?? null) }}">
                                        {{ match ($h['winner'] ?? '') { 'blue' => trans('echovr-match::match.blue'), 'orange' => trans('echovr-match::match.orange'), 'tie' => trans('echovr-match::match.tie'), default => '—' } }}
                                    </td>
                                    <td style="{{ $cell }};white-space:normal">
                                        {{ collect($h['players'] ?? [])->where('team', '!=', 'spectator')->pluck('name')->join(', ') ?: '—' }}
                                    </td>
                                </tr>
                            @endforeach
                        </tbody>
                    </table>
                </div>
            @endif
        </x-filament::section>
    </div>
</x-filament-panels::page>
