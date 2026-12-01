# PerfectOddsBot

[Web Dashboard](https://bot.perfectfall.com)

PerfectOddsBot is a Discord bot designed to create and manage bets with imaginary points, run an optional collectible card game, and power a full server Movie Club—synced with a web dashboard at https://bot.perfectfall.com.

## Features

- Create and manage bets with multiple options and American odds.
- Users can place bets on available options and combine open bets into multi-leg parlays.
- Automated College Football (CFB) and College Basketball (CBB) betting with live lines, team subscriptions, auto-locking, and auto-payouts (Premium).
- Admins can lock bets to prevent further betting and resolve bets to distribute points based on the outcome.
- Users can view their points, stats, and the leaderboard, and earn points for sending messages.
- **Card game layer**: spend points to draw cards or buy from the store, unlock expansion decks (**Tarot**, **Collegiate**, **Syndicate**), build an inventory, and trigger effects that impact points, bets, and other users.
- **Movie Club & Watchlist expansion**: manage shared server watchlists (and a cross-server personal watchlist) with automatic TMDB/IMDb posters, trailers, runtime, genres, and streaming availability, plus weighted wheel spins, polls, 1–10 ratings & mini-reviews, anonymized cross-server community reviews, and Rating Over/Under bets.
- **Web Dashboard**: manage bets, live CFB/CBB slates, watchlists with embedded trailers, Insights charts, server settings, JSON import/export, and optional public read-only share links at https://bot.perfectfall.com.

## Card Game

PerfectOddsBot includes an optional “card game” that sits on top of the points + betting system.

### How drawing cards works

- **Command**: Use `/draw-card` to draw a random card from the deck, or `/store` to purchase specific cards directly.
- **Cost & pool**: Drawing costs points and (by default) the same amount is added to your server’s **Pool**. Some cards can also add/remove points from the pool. Certain Mythic cards pay out from the pool.
- **Cooldown cycle + escalating price**: Each user has a draw “cycle” that resets every (default: 60 minutes).
  - 1st draw in the cycle costs `CardDrawCost` (default: 10 points)
  - 2nd draw costs `CardDrawCost * 10`
  - 3rd+ draws cost `CardDrawCost * 50`
- **Server toggle**: Admins can enable/disable drawing per server with `/toggle-card-drawing` or via the web dashboard.
- **Rarities & expansion decks**: Cards come in **Common**, **Uncommon**, **Rare**, **Epic**, and **Mythic** rarities, with optional themed expansion decks (**Tarot**, **Collegiate**, and **Syndicate**).
- **Subscription-gated cards**: Some cards are only eligible if your server has a subscribed team set via `/subscribe-to-team` (these are treated as “premium” cards in the deck logic).

### Instant cards vs inventory cards

When you draw a card, it either:

- **Resolves immediately**: the handler runs right away (e.g. gain/lose points, steal points, global effects).
- **Goes into your inventory**: some cards are stored in `UserInventory` so they can be consumed later.
  - Use `/my-inventory` to see what you’re holding and `/recap` to review your recent card play history.
  - Some inventory cards are **automatic** and trigger on the next applicable event (usually bet resolution), then get consumed.
  - Some inventory cards are **playable** (manual). Currently, `/play-card` supports **STOP THE STEAL** (cancel an active bet you’ve placed).

### Follow-up selections (targets, bets, choices)

Some cards require extra input after you draw them:

- **Target a user**: you’ll be prompted to pick a user (examples: Petty Theft, The Jester, Bet Freeze, Grand Larceny, Anti-Anti-Bet, Hostile Takeover).
- **Target a bet**: you’ll be prompted to pick an active bet you placed (example: Uno Reverse).
- **Choose an option**: choice cards will prompt a selection (example: The Gambler).

### Scheduled card maintenance

Some card effects are handled by scheduled jobs:

- **Every hour**: collect **Loan Shark** debts after they mature, and expire **Vampire** cards after 24 hours.

## Movie Club & Watchlist

PerfectOddsBot includes an optional Movie Club & Watchlist module that works in Discord and on the web dashboard.

- **Shared & personal lists**: Organize multiple server lists (e.g. Movie Club, Anime, TV) plus a cross-server personal watchlist.
- **Rich metadata**: Adding titles via `/watchlist add` (by title search or IMDb link) automatically fetches posters, trailers, runtime, genres, IMDb/TMDB scores, and where-to-watch streaming providers.
- **Wheel spins & polls**: Pick the next watch via fair weighted `/watchlist spin` (manual or automated weekly/monthly schedules with optional auto-created discussion threads) or `/watchlist poll` (multi-title voting polls and quick interest checks).
- **Ratings, Insights & Rating O/U bets**: Rate titles 1.0–10.0 with optional mini-reviews via `/watchlist rate` or the web dashboard, browse anonymized cross-server community reviews, view Insights charts, import/export JSON watchlists, share a read-only public link, and create Server Rating Over/Under bets.

## Commands

### Slash Commands

| Command | Description | Admin Only | Premium | Ephemeral |
|---|---|---|---|---|
| `/help` | Show this help message with all available commands | No | No | Yes |
| `/config` | Open the PerfectOddsBot web portal to manage server settings, watchlists, and bets | No | No | Yes |
| `/my-points` | Display your current point total | No | No | Yes |
| `/my-stats` | Show your betting statistics | No | No | Yes |
| `/leaderboard` | Display the leaderboard with the top users based on points | No | No | No |
| `/my-bets` | Display your active bets not yet resolved | No | No | Yes |
| `/my-parlays` | Show your active parlays | No | No | Yes |
| `/create-parlay` | Create a parlay by combining multiple open bets | No | No | No |
| `/draw-card` | Draw a random card from the deck (cost increases per draw cycle; adds to pool) | No | No | No |
| `/store` | Purchase specific cards directly from the store | No | No | Yes |
| `/my-inventory` | View the cards currently in your hand | No | No | Yes |
| `/play-card` | Play a card from your inventory | No | No | Yes |
| `/recap` | View your recent card play history | No | No | Yes |
| `/watchlist view` | Browse and filter a server watchlist or your personal watchlist | No | No* | Yes |
| `/watchlist add` | Add a movie or TV show by title search or IMDb link | No | No* | No |
| `/watchlist remove` | Remove an item from a watchlist (your own picks, or any for admins) | No | No* | Yes |
| `/watchlist rate` | Rate a title (1.0–10.0) and leave an optional mini-review | No | No* | Yes |
| `/watchlist spin` | Spin the wheel to pick the next title | Yes** | No* | No |
| `/watchlist poll` | Start an interactive watchlist poll or quick interest check | Yes | No* | No |
| `/create-bet` | Create a new bet with specified options and odds | Yes | No | No |
| `/give-points` | Give points to a specific user | Yes | No | No |
| `/reset-points` | Reset all users' points to a default value | Yes | No | No |
| `/set-betting-channel` | Set the current channel to your Server's 'bet channel' where auto msgs get sent | Yes | No | Yes |
| `/set-points-per-message` | Set the amount of points a user will receive for each message they send | Yes | No | Yes |
| `/list-cfb-games` | List this weeks CFB games and their current lines | No | Yes | Yes |
| `/list-cbb-games` | List the currently open CBB games | No | Yes | Yes |
| `/create-cfb-bet` | Create new CFB bet for provided game id | No | Yes | No |
| `/create-cbb-bet` | Create new CBB bet for provided game id | No | Yes | No |
| `/subscribe-to-team` | Choose a College team to subscribe to all CFB & CBB events for | Yes | Yes | Yes |
| `/toggle-card-drawing` | Toggle card drawing on/off for this server | Yes | No | Yes |

\* Watchlist commands require the Movie Club / Watchlist expansion. \*\* Personal list spins are open to all members.

### Interactions (Buttons)

- **Placing Bets:** Users can place bets by clicking the corresponding button on a bet message (or from the web dashboard).
- **Lock Bet:** Admins can lock a bet to prevent further betting.
- **Resolve Bet:** Admins can resolve a bet to determine the winning option and distribute points accordingly.
- **Watchlists & Polls:** Members can vote on polls, rate titles, and jump to the web dashboard directly from interactive buttons.

### Schedule
- **Every day at 9am EST**: CFB Lines checked and updated
- **Every 5 minutes**: CFB & CBB Bets checked for game started to lock the bet, expired watchlist polls closed, and scheduled watchlist wheel spins triggered
- **Every hour**: CFB & CBB Bets checked for game ended to payout bet
- **Every hour**: Card maintenance (Loan Shark collections, Vampire expirations)

## Privacy Information

### Data Collected

PerfectOddsBot collects and stores the following data:

- **User IDs and Guild IDs:** To track points, bets, watchlists, and settings tied to specific users and Discord servers.
- **Bets and Bet Entries:** Information about the bets created and the entries (bets and parlays placed by users).
- **Card game state:** Server pool balance, per-user draw cooldown state, and per-user card inventory (including any card targets like a bet or user).
- **Watchlist & Movie Club data:** Watchlist lists, titles, tags, polls, votes, and member ratings/reviews.

### Data Usage

The data collected by PerfectOddsBot is used solely to provide betting, card game, Movie Club, and web dashboard functionalities within Discord. No personal data is shared with third parties. Cross-server community review carousels strip all usernames, Discord user IDs, and server names.

### Data Retention

Data is retained as long as the bot is active in a server. Server admins can wipe watchlist data or all server data at any time from **Settings -> Danger Zone** on the web dashboard, or users can request deletion of their data if the bot is removed.

## License

This project is licensed under the MIT License. See the [LICENSE](LICENSE) file for more details.
