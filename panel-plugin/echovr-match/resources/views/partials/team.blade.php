@php
    use MarshmallowMia\EchoVrMatch\Services\Format;
    $players = $team['players'] ?? [];
    $cell = 'padding:.35rem .5rem;text-align:right;white-space:nowrap';
    $head = $cell . ';font-size:.75rem;font-weight:600;opacity:.7';
@endphp
<x-filament::section>
    <x-slot name="heading">
        <span style="color:{{ Format::teamColor($side) }}">{{ trans('echovr-match::match.' . $side) }}</span>
        @if ($scored ?? false)
            <span style="margin-left:.5rem;font-variant-numeric:tabular-nums">{{ Format::points($team['points'] ?? 0) }}</span>
        @endif
    </x-slot>
    @if (count($players) === 0)
        <p style="font-size:.875rem;opacity:.6">—</p>
    @else
        <table style="width:100%;border-collapse:collapse;font-size:.875rem;font-variant-numeric:tabular-nums">
            <thead>
                <tr style="border-bottom:1px solid rgb(127 127 127 / .25)">
                    <th style="{{ $head }};text-align:left">{{ trans('echovr-match::match.cols.player') }}</th>
                    <th style="{{ $head }}">{{ trans('echovr-match::match.cols.ping') }}</th>
                </tr>
            </thead>
            <tbody>
                @foreach ($players as $p)
                    <tr style="border-bottom:1px solid rgb(127 127 127 / .12)" wire:key="{{ $side }}-{{ $p['slot'] ?? $loop->index }}">
                        <td style="{{ $cell }};text-align:left;font-weight:500">{{ $p['name'] }}</td>
                        <td style="{{ $cell }};color:{{ Format::pingColor($p['ping'] ?? null) }}">{{ $p['ping'] ?? '' }}</td>
                    </tr>
                @endforeach
            </tbody>
        </table>
    @endif
</x-filament::section>
