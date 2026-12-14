# PerfectOddsBot

[Web Dashboard & Discord Activity](https://bot.perfectfall.com) · [Discord App Directory](https://discord.com/discovery/applications/1277792972418711632) · [PerfectOdds Pro Store](https://discord.com/discovery/applications/1277792972418711632/store)

**PerfectOddsBot** is a Discord bot, native Discord Activity, and web dashboard for virtual Server Points betting, timed competitions, a full server economy & store, tournaments and official sports playoff brackets, collectible card games, and Movie, TV & Book Clubs—localized across **8 languages** (`en-US`, `ja`, `ko`, `es`, `pt-BR`, `de`, `fr`, `zh-TW`).

Every wager, duel, store item, and card draw runs exclusively on free virtual Server Points (never real money).

---

## Key Features

### 1. Server Betting & Automated Live Sportsbooks
- **Custom Server Bets & Multi-Leg Parlays:** Run fixed-odds house betting markets with American odds, optional auto-lock timers (`30m`–`90d`), multi-leg parlays, `/my-bets`, `/my-stats`, and `/leaderboard`.
- **Multi-Option Markets (3–10 Outcomes) [Pro]:** Create trivia, awards night, reality TV, and multi-outcome group wagers with Discord select-menu betting.
- **Automated Live Sports Betting (8 Leagues) [Pro]:** Browse `/sports-lines` and post `/sports-bet` spreads & moneylines across **NFL, NBA, MLB, NHL, EPL, UFC, CFB, and CBB**, plus team subscriptions that auto-post upcoming matchups, auto-lock at kickoff/tipoff, and auto-settle payouts and pushes.

### 2. Points Competitions & Brackets
- **Timed Points Competitions (`/competition`):** Run competitive seasons with an end countdown, optional `reset-on-start` / `reset-on-end` balance resets (preserving held cards & marketplace listings while clearing expired curses/debts), automatic Discord Winner Role assignment, end-of-season auto-computed Superlatives, Past Winners history, and Legacy Hall of Fame entries.
- **Showdown & Player Tournament Brackets (`/bracket`):** Run voting Showdowns (including one-click Watchlist imports) and admin-scored Player Tournaments up to 8 entrants free (16/32/64 entrants, Bracket Challenge prediction leaderboards, and Overall Winner Futures with **Pro**), with 2-option Matchup ML bets.
- **Official Sports Playoff & March Madness Brackets [Pro]:** One-click auto-synced postseason brackets (March Madness, CFP, NFL/NBA/NHL/MLB Playoffs) with live ESPN score syncing, automatic round advancement, and matchup betting.

### 3. Server Economy, Store 2.0, Quests & Active Chat Drops
- **Daily Habits & Social Play:** Earn chat message rewards, claim escalating streaks with `/daily`, send 0%-tax transfers with `/tip`, and challenge friends to 0%-rake head-to-head `/duel` wagers (**Coin Flip**, **Dice High Roll**, or **Rock-Paper-Scissors**).
- **Weekly Quests (`/quests`):** Deals 3 personalized weekly quests per active member every Monday at 00:00 UTC (scaled to active modules, with 1 free weekly reroll and a **Weekly Sweep Bonus**).
- **Opt-In Active Chat Drops:** Admins can opt specific channels into organic **Quick Claim** and **Flash Challenge** trivia drops during live conversations (defaults off).
- **Server Store 2.0 (`/store`):** Stock **Discord Role Rewards**, **Custom Vouchers** (backed by an admin Fulfillment Queue), **Streak Freeze**, **Wheel Boost Tickets**, and customizable Card Store items (up to 5 custom store items free; unlimited with **Pro**).
- **Custom Server Currency Branding [Pro]:** Give your server its own custom currency name and emoji (e.g., `🪙 Bux`, `🍿 Popcorn`) across Discord embeds and the Portal.

### 4. Collectible Card Game & P2P Marketplace
- **4 Deck Expansions:** Play with the **Core** deck plus toggleable **Tarot**, **Collegiate**, and **Syndicate** expansions via `/draw-card`, `/store`, `/my-inventory`, `/play-card`, and `/recap`.
- **Server Pool Mechanics:** Card draws scale per cycle (`1x → 10x → 50x` base cost) and feed the server Pool; Mythic pulls and special cards interact dynamically with the Pool, balances, and active bets.
- **Player-to-Player Card Marketplace:** List clean, unplayed positive cards at fixed Buy-Now prices for up to 7 days with automatic escrow, auto-expiry returns, and a 5% sale fee routed to the server Pool.
- **Custom Server Cards [Pro]:** Create up to 25 server-specific custom cards mixed into `/draw-card` using safe bounded effect templates (`gain_points`, `lose_points_pool`, `steal_random`, `gift_random`, `pool_slice`, `flavor_only`).

### 5. Movie, TV & Book Clubs (Watchlists)
- **Customizable Media & Reading Lists (`/watchlist`):** Track **Movies**, **TV Shows** (with multi-episode watchalong pacing), and **Books** (with chapter/page milestones) in shared server lists and a cross-server personal list.
- **Rich Metadata:** Automatic TMDB, IMDb, Open Library, and Google Books lookup with posters/covers, trailers, runtime, external scores, and streaming availability.
- **Weighted Wheel Spins, Polls & Ratings:** Pick what's next with fair weighted or Store-ticket-boosted wheel spins (manual or scheduled weekly/monthly with optional discussion threads), voting polls, 1–10 member ratings, anonymized cross-server reviews, Insights analytics, and **Rating Over/Under** bets.

---

## Free vs. PerfectOdds Pro

> Managed directly through **Discord Server Subscriptions** — upgrading unlocks Pro perks for everyone in the subscribed server.

| Capability | Free Forever | PerfectOdds Pro |
|---|---|---|
| Custom 2-option fixed-odds bets, Parlays & Leaderboard | Included | Included |
| Multi-option custom bets (3–10 outcomes) | — | Included |
| Automated live sports betting & payouts (8 leagues) | — | Included |
| Timed Points Competitions, Winner Roles & Superlatives | Included | Included |
| Showdown & Player Tournament Brackets | Up to 8 entrants | Up to 64 entrants + Bracket Challenges & Futures |
| Official Auto-Synced Playoff & March Madness Brackets | — | Included |
| `/daily`, `/tip`, `/duel`, Weekly Quests & Active Chat Drops | Included | Included |
| Server Store 2.0 (Roles, Vouchers, Utilities) | Up to 5 custom items | Unlimited custom items |
| Collectible Card Game (Core, Tarot, Collegiate, Syndicate) & P2P Marketplace | Included | Included |
| Custom Server Cards | — | Up to 25 custom cards |
| Custom Server Currency Name & Emoji | — | Included |
| Movie, TV & Book Clubs (Watchlists, Spins, Polls, Ratings) | Included | Included |
| Native Discord Activity, Web Portal & 8 Languages | Included | Included |

---

## Card Game Overview

- **Instant vs. Held Cards:** Cards either resolve immediately upon drawing or enter your inventory (`UserInventory`) for automatic triggers on bet settlement or manual activation via `/play-card` (including **STOP THE STEAL**, **Pool Boy**, **The Emperor**, and **Syndicate** cards).
- **2-Option vs. Multi-Option Safety:** **Uno Reverse** and **Emotional Hedge** strictly scope to eligible 2-option markets so multi-option bets and Bracket Futures stay balanced, while **Snip Snap**, **Loaded Dice**, **Double Down**, **Bet Insurance**, **Get Out of Jail Free**, **The Gambler**, **Brass Knuckles**, and **STOP THE STEAL** support multi-option markets.
- **Season Reset Fairness:** Starting or ending a Points Competition with a balance reset clears active card debts, timed/applied curses, bet/duel lockouts, and server-wide timers (`Emperor`, `Bagman`, `PoolDrain`) while preserving unplayed held cards and open Marketplace listings.

---

## Commands

### Slash Commands

| Command | Description | Admin Only | Pro | Ephemeral |
|---|---|---|---|---|
| `/help` | Browse commands by category inside Discord | No | No | Yes |
| `/config` | Launch the Discord Activity or open the Web Portal for server settings & management | No | No | Yes |
| `/my-stats` | Show your betting record and win/loss statistics | No | No | Yes |
| `/leaderboard` | Display server members ranked by balance | No | No | No |
| `/my-bets` | View your active straight bets and multi-leg parlays | No | No | Yes |
| `/create-parlay` | Combine multiple open bets into a multi-leg parlay | No | No | No |
| `/create-bet` | Create a custom wager with options, odds, and optional auto-lock timer (`30m`–`90d`) | Yes\* | No | No |
| `/bracket` | Inspect or vote in an active Showdown, Player Tournament, or Official Sports bracket | No | No | Yes |
| `/competition start` | Start a timed Points Competition with optional resets, tiebreak mode & winner role | Yes | No | No |
| `/competition status` | View active competition standings and time remaining | No | No | No |
| `/sports-lines` | List upcoming matchups and live lines across NFL, NBA, MLB, NHL, EPL, UFC, CFB & CBB | No | Yes | Yes |
| `/sports-bet` | Post an automated spread or moneyline bet for any supported sport | No | Yes | Yes |
| `/daily` | Claim your daily check-in reward and extend your streak | No | No | No |
| `/tip` | Send server currency directly to another member (`0%` tax) | No | No | No |
| `/duel` | Challenge a member to a `0%`-rake Coin Flip, Dice Roll, or RPS wager duel | No | No | No |
| `/quests` | View your Weekly Quests, use your weekly reroll, and claim rewards + Sweep Bonus | No | No | Yes |
| `/store` | Browse and buy Role Rewards, Vouchers, Streak Freeze, Wheel Boosts & Cards | No | No | Yes |
| `/my-inventory` | View your balance, owned store items/vouchers, and held cards | No | No | Yes |
| `/draw-card` | Draw a random card from enabled decks (scales per cycle; feeds Server Pool) | No | No | No |
| `/play-card` | Activate a playable card from your inventory | No | No | Yes |
| `/recap` | Review your recent card draw and play history | No | No | Yes |
| `/watchlist view` | Browse and filter server clubs or your personal watchlist | No | No\*\* | Yes |
| `/watchlist add` | Add a movie, TV show, or book by title search or IMDb link | No | No\*\* | No |
| `/watchlist remove` | Remove a watchlist item (your own picks, or any for admins) | No | No\*\* | Yes |
| `/watchlist rate` | Rate a title `1.0–10.0` with an optional mini-review | No | No\*\* | Yes |
| `/watchlist spin` | Run a fair or boosted weighted wheel spin to pick the next title | Yes\*\*\* | No\*\* | No |
| `/watchlist poll` | Start an interactive watchlist voting poll or interest check | Yes | No\*\* | No |

\* Configurable per server (`Admins`, `Specific Role`, or `Everyone`) in **Settings → Betting**.  
\*\* Requires enabling the free Clubs / Watchlist module in server settings.  
\*\*\* Personal list spins are open to all members.

### Scheduled Background Jobs
- **Every minute:** Auto-completes ended Points Competitions, expires unclaimed Active Chat Drops after 2 minutes, returns expired 7-day Card Marketplace listings, and runs Club spins/polls/Rating O/U cutoffs.
- **Every 5 minutes:** Auto-locks open sports bets once games begin (or UFC bouts go live).
- **Every 15–30 minutes [Pro]:** Settles finished sports matchups, parlays & pushes across all 8 leagues and syncs Official Sports Playoff brackets.
- **Every hour:** Refreshes card decks, processes Loan Shark/Vampire/Leech/Hanged Man timers, checks upcoming 24h subscribed matchups [Pro], and prunes expired card play logs.
- **Daily at 9:00 AM ET [Pro]:** Refreshes CFB, NFL, EPL & UFC lines and posts upcoming subscribed matchups.
- **Weekly (Monday 00:00 UTC):** Deals fresh Weekly Quests and resets weekly reroll allowances.

---

## Privacy Information

### Data Collected
- **User & Guild Identifiers:** Discord User IDs, Guild IDs, and display names needed to maintain balances, leaderboards, streaks, quests, store purchases, and permissions.
- **Wagers & Competitions:** Custom/sports bets, parlays, competition standings, superlative awards, and brackets.
- **Store, Cards & Marketplace:** Server Store items, voucher fulfillment logs, server Pool balances, card draw cooldowns, active card inventories/targets, and P2P marketplace listings.
- **Clubs & Watchlists:** Watchlist lists, media entries, episode/reading checkpoints, polls, and ratings/reviews.

### Data Usage & Control
- Data is used solely to run PerfectOddsBot inside Discord and the web console (`https://bot.perfectfall.com`). Zero real money is ever processed, and personal data is never sold or shared with third parties.
- Cross-server review carousels strip all usernames, Discord IDs, and server names.
- Server administrators can export watchlists or wipe module/all server data anytime from **Settings → Danger Zone**.

---

## License

This project is licensed under the MIT License. See [LICENSE](LICENSE) for details.
