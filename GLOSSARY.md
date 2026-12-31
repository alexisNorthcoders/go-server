# go-server

Accounts, scores and ratings for the games. The multiplayer server reports match results here.

## Language

**Account**: a registered user (a row in `users`). Only Accounts have a Rating.
**Guest**: someone playing with an anonymous token. Their token carries the username `"anonymous"`, but the reliable test is that the `userId` is not a registered user.
**Ranked match**: a multiplayer match whose result changes Ratings.
**Round**: one game from the first move to the last, as the multiplayer server reports it: who played, and how it went for each.
**Record**: how many Rounds an Account has won, lost and drawn, in total and against each bot.
**Achievement**: something an Account earns once by playing, such as beating a bot. Granted here, from its Rounds; never by a client.
**Campaign game**: a Round with a goal and up to three stars, played alone or against a bot. The multiplayer server decides the stars.
**Star**: what an Account keeps from a campaign game: its best, never fewer. Won in a Round, or claimed.
**Claimed star**: a star of the first map won as a Guest, which an Account takes over on the client's word. Never paid for.
**Rating**: an Account's Glicko-2 skill estimate, 1500 by default. Each Ranked match is its own rating period.
**Provisional**: a Rating based on fewer than 5 Ranked matches.
**Stand-in**: a bot that plays a Ranked match in place of a human. It has a fixed Rating that is never stored or changed; it only serves as the opponent's rating in the calculation.
**Forfeit**: a Ranked match ended by one side giving up. It counts as a loss for that side.
