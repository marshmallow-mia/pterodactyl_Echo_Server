@php
    use MarshmallowMia\EchoVrMatch\Services\MatchReader;
    $err = $match['error'] ?? null;
@endphp
@if ($err)
    <p style="margin-top:.75rem;font-size:.875rem;opacity:.75">{{ trans($err === MatchReader::MISSING ? 'echovr-match::match.missing' : 'echovr-match::match.unreachable') }}</p>
@endif
