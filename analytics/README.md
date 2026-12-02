# Analytics

## Logs

Every game writes per-turn CSV logs to `analytics/logs/<game>/` (gitignored, newest 20 games kept):

- `turns.csv`: one row per agent per in-game day (`turn,month,day,agent,plot,alive,food,mind,harvested,eaten,score,exclusions,error`)
- `agents.csv`: who each agent is (`agent,team,team_name,policy,name`)

Headless runs log with `go run ./cmd/society -turn-log analytics/logs/<name>`. Set `TURN_LOG_DIR` to log somewhere else, or `TURN_LOG_DIR=off` to turn logging off.

## Leaderboard report

```sh
node analytics/analyse.mjs                # newest game
node analytics/analyse.mjs analytics/logs/<game>
```

This prints a leaderboard and writes `analytics/logs/<game>/report/`:

| File                | Contents                                                                                       |
| ------------------- | ---------------------------------------------------------------------------------------------- |
| `leaderboard.html`  | Interactive chart of every team over time. Click a day to see the standings and stats that day |
| `team_summary.csv`  | Final standings with detailed numbers per team                                                 |
| `agent_summary.csv` | Every individual ranked by game score                                                          |
| `team_daily.csv`    | Each team's rank, score, gain, survival and resources on every day                             |
| `monthly.csv`       | Each team's mean score per month and who won it                                                |

Teams are ranked by **score per individual**: the mean of each individual's game total (monthly scores added together), so teams of different sizes compare fairly.

Each team's day gets a chess.com-style grade from its daily gain compared with the other teams that day: `!!` brilliant (best gain and took the lead), `!` great, `★` best, `✓` excellent/good, `?!` inaccuracy, `?` mistake, `??` blunder (at or near the worst gain). **Accuracy** is the average over the game of 100 × (1 − how far the team's gain fell between the day's best and worst).
