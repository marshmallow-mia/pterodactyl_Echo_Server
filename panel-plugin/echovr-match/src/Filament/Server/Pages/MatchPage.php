<?php

namespace MarshmallowMia\EchoVrMatch\Filament\Server\Pages;

use App\Models\Server;
use BackedEnum;
use Filament\Facades\Filament;
use Filament\Pages\Page;
use MarshmallowMia\EchoVrMatch\Services\MatchReader;

/** A server's match: scoreboard, events and finished matches. */
class MatchPage extends Page
{
    protected static string|BackedEnum|null $navigationIcon = 'tabler-trophy';

    protected static ?int $navigationSort = 1;

    protected static ?string $slug = 'match';

    protected string $view = 'echovr-match::pages.match';

    public static function getNavigationLabel(): string
    {
        return trans('echovr-match::match.nav');
    }

    public function getTitle(): string
    {
        return trans('echovr-match::match.title');
    }

    public static function canAccess(): bool
    {
        return parent::canAccess() && MatchReader::isEcho(Filament::getTenant());
    }

    protected function server(): Server
    {
        /** @var Server $server */
        $server = Filament::getTenant();

        return $server;
    }

    protected function getViewData(): array
    {
        $server = $this->server();
        $match = MatchReader::match($server);

        return [
            'match' => $match,
            'status' => MatchReader::status($server)['data'],
            'history' => MatchReader::history($server),
            'poll' => config('echovr-match.poll.page', '3s'),
        ];
    }
}
