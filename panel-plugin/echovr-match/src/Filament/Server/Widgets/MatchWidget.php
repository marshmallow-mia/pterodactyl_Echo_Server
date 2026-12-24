<?php

namespace MarshmallowMia\EchoVrMatch\Filament\Server\Widgets;

use App\Models\Server;
use Filament\Facades\Filament;
use Filament\Widgets\Widget;
use MarshmallowMia\EchoVrMatch\Filament\Server\Pages\MatchPage;
use MarshmallowMia\EchoVrMatch\Services\MatchReader;

/** The live match above the console of an Echo VR server. */
class MatchWidget extends Widget
{
    protected string $view = 'echovr-match::widgets.match';

    protected int|string|array $columnSpan = 'full';

    protected static bool $isLazy = false;

    public ?Server $server = null;

    public static function canView(): bool
    {
        $server = Filament::getTenant();

        return $server instanceof Server && MatchReader::isEcho($server);
    }

    protected function getViewData(): array
    {
        $server = $this->server ?? Filament::getTenant();

        return [
            'match' => MatchReader::match($server),
            'status' => MatchReader::status($server)['data'],
            'pageUrl' => MatchPage::getUrl(tenant: $server),
            'poll' => config('echovr-match.poll.widget', '3s'),
        ];
    }
}
