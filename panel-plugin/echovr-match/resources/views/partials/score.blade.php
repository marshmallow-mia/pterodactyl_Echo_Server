@php use MarshmallowMia\EchoVrMatch\Services\Format; @endphp
{{-- Big blue : orange score with clock and what the match is doing. --}}
@if (isset($m['blue'], $m['orange']))
    <div style="display:flex;align-items:center;gap:.75rem;font-variant-numeric:tabular-nums">
        @if (!empty($m['scored']))
            <span style="font-size:{{ $size ?? '2rem' }};font-weight:700;color:{{ Format::BLUE }}">{{ Format::points($m['blue']['points'] ?? 0) }}</span>
            <span style="font-size:1.25rem;opacity:.5">:</span>
            <span style="font-size:{{ $size ?? '2rem' }};font-weight:700;color:{{ Format::ORANGE }}">{{ Format::points($m['orange']['points'] ?? 0) }}</span>
        @endif
        <span style="display:flex;flex-direction:column;line-height:1.2;margin-left:.5rem">
            <span style="font-size:1.125rem;font-weight:600">{{ $m['clock_display'] ?? '' }}</span>
            <span style="font-size:.75rem;opacity:.7">
                {{ $m['status'] ?? '' }}
                @if (!empty($m['round'])) · {{ trans('echovr-match::match.round_n', ['n' => $m['round']]) }} @endif
            </span>
        </span>
    </div>
@endif
