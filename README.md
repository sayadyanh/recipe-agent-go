# recipe-agent-go

[![CI](https://github.com/sayadyanh/recipe-agent-go/actions/workflows/ci.yml/badge.svg)](https://github.com/sayadyanh/recipe-agent-go/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go)
![License: MIT](https://img.shields.io/badge/license-MIT-green)

A cooking agent in Go. Claude plans the answer; an MCP server supplies the facts.
Nutrition is computed in code from USDA data, never estimated by the model.

A real run (`claude-opus-5-5`, medium effort). Lines starting with `→` and `✓` are the agent's tool calls on the MCP server:

```text
$ recipe-agent "Plan three vegetarian dinners under 30 minutes for 4 people, with calories per serving, and one shopping list"
→ search_recipes {"diets":["vegetarian"],"meal":"dinner","max_minutes":30,"limit":10}
✓ search_recipes (1 ms)
→ shopping_list {"recipes":[{"id":"black-bean-tacos","servings":4},{"id":"tomato-basil-pasta","servings":4},{"id":"tofu-vegetable-stir-fry","servings":4}]}
✓ shopping_list (2 ms)
Here are three vegetarian dinners for 4. Each one takes 25 minutes or less.

| Dinner | ID | Time | Calories per serving | Protein per serving |
|---|---|---|---|---|
| Black Bean Tacos | `black-bean-tacos` | 20 min | 506 | 17.4 g |
| Cherry Tomato and Basil Pasta | `tomato-basil-pasta` | 20 min | 561 | 17.3 g |
| Tofu and Vegetable Stir-Fry | `tofu-vegetable-stir-fry` | 25 min | 291 | 20.9 g |

Traditional parmesan is made with animal rennet, which some vegetarians avoid. If that matters to you,
buy a vegetarian hard cheese for the pasta. Some cheddar uses it too, so check the label.

## Shopping list (for 4 servings of each dinner)
```

<details>
<summary>The rest of the answer: the shopping list</summary>

```text
**Fruit and vegetables**
- 2 avocados
- ½ cup basil
- 300 g broccoli
- 1 medium carrot
- 500 g cherry tomatoes
- ¼ cup cilantro
- 6 garlic cloves
- 2 tsp ginger
- 2 limes
- 1 red bell pepper
- 1 medium red onion

**Dairy**
- 80 g cheddar
- 40 g parmesan

**Fridge**
- 400 g firm tofu

**Bakery**
- 8 corn tortillas

**Pantry**
- 5 tbsp olive oil
- 2 tbsp vegetable oil
- 1 tsp sesame oil
- 3 tbsp soy sauce
- 400 g spaghetti

**Canned food**
- 480 g black beans (about two 15-oz cans, drained)

**Baking**
- 1 tbsp brown sugar
- 2 tbsp cornstarch

**Spices**
- 1 tsp chili powder
- 1 tsp cumin
- ½ tsp red pepper flakes
- ¾ tsp salt

You probably already have most of the oils, spices and baking items.
```

</details>

The times, calories and protein come from `search_recipes` and the amounts from `shopping_list`. Claude chose
the recipes, wrote the table and added the notes about parmesan and canned beans.

![Demo: listing and calling the MCP tools](docs/demo.gif)

## What's in it

- **An MCP server** (`recipe-mcp`) with four read-only tools. It works with Claude Desktop, Claude Code
  or any MCP client, over stdio or streamable HTTP.
- **An agent** (`recipe-agent`): a tool-calling loop on the Claude Messages API that uses the same tools
  through an MCP client session.
- **Retrieval over a recipe catalog**: BM25 ranking with hard filters for diet, meal, time and excluded ingredients.
- **Nutrition from data**: 96 ingredients from USDA FoodData Central. Each one cites its USDA record, and
  the table can be rebuilt from the public download with one script.
- **Tests with no network**: the agent loop runs against a fake Messages API and the real MCP server in memory.

## Architecture

```mermaid
flowchart LR
    user([User]) --> agent["recipe-agent<br/>tool-calling loop"]
    agent <-->|"Messages API<br/>tool_use / tool_result"| claude[Claude]
    agent <-->|"MCP: in-process,<br/>stdio or HTTP"| server["recipe-mcp<br/>MCP server"]
    desktop(["Claude Desktop, Claude Code,<br/>any MCP client"]) <-->|MCP| server
    server --> tools["search_recipes<br/>get_recipe<br/>nutrition_facts<br/>shopping_list"]
    tools --> catalog[("Recipe catalog<br/>26 recipes")]
    tools --> usda[("USDA nutrition table<br/>96 ingredients")]
```

One question, step by step:

1. The agent lists the server's tools over MCP and passes their JSON Schemas to Claude as tool definitions.
2. Claude answers with one or more `tool_use` blocks. The agent runs them on the MCP server at the same
   time and sends all the results back in one message.
3. This repeats until Claude stops calling tools and writes its answer, up to a limit of 12 turns.

## Tools

| Tool | What it does |
|---|---|
| `search_recipes` | Keyword search (BM25) with filters: `diets`, `meal`, `max_minutes`, `exclude_ingredients`, `limit`. Returns summaries with calories and protein per serving. |
| `get_recipe` | One recipe with ingredients scaled to any number of servings ("4½ cloves of garlic"), steps, diet labels and nutrition per serving. |
| `nutrition_facts` | Calories, protein, fat, carbs, fiber, sugar and sodium for any ingredient list. Unknown ingredients are listed, not guessed. |
| `shopping_list` | Combines several recipes into one list grouped by store aisle, with whole items rounded up. |

Unknown ingredients are reported, and the total says it is incomplete:

```text
$ recipe-agent call nutrition_facts '{"ingredients":[
    {"name":"rolled oats","quantity":0.5,"unit":"cup"},
    {"name":"banana","quantity":1,"unit":"piece"},
    {"name":"peanut butter","quantity":1,"unit":"tbsp"},
    {"name":"oat milk","quantity":200,"unit":"ml"}]}'
{
  "complete": false,
  "total": { "kcal": 355, "protein_g": 10.2, "fat_g": 11.3, "carbs_g": 58, ... },
  "unmatched": [
    { "input": "200 ml oat milk", "reason": "\"oat milk\" is not in the ingredient table" }
  ],
  ...
}
```

## Quick start

You need Go 1.26 or later.

**Try the tools without an API key:**

```sh
go run ./cmd/recipe-agent tools
go run ./cmd/recipe-agent call search_recipes '{"query":"curry","diets":["vegan"]}'
go run ./cmd/recipe-agent call get_recipe '{"id":"orange-chicken","servings":6}'
```

**Ask the agent.** Sign in with `ant auth login` (or set `ANTHROPIC_API_KEY`), then:

```sh
go run ./cmd/recipe-agent "What can I make in 20 minutes without dairy?"
go run ./cmd/recipe-agent            # chat; an empty line ends it
```

The agent uses `claude-opus-5-5` at `medium` effort by default. Change them with `-model` and `-effort`.

**Use the tools in Claude Desktop.** Build the server, then add it to `claude_desktop_config.json`:

```sh
go build -o bin/ ./cmd/...
```

```json
{
  "mcpServers": {
    "recipes": { "command": "/absolute/path/to/bin/recipe-mcp" }
  }
}
```

**Use the tools in Claude Code:**

```sh
claude mcp add recipes -- /absolute/path/to/bin/recipe-mcp
```

**Run it as a remote server:**

```sh
go run ./cmd/recipe-mcp -http :8080          # or: docker build -t recipe-mcp . && docker run -p 8080:8080 recipe-mcp
go run ./cmd/recipe-agent -mcp-url http://localhost:8080/mcp "Something with salmon?"
```

## Design decisions

**Numbers come from code, not from the model.** A language model asked for calories gives a
plausible number that changes from run to run. Here the model only chooses ingredients and amounts.
Grams, calories and macros come from USDA per-100 g values. Volumes convert through USDA's own
portion weights (1 cup of flour = 125 g). If an ingredient or a unit can't be converted, the tool
says so and marks the total incomplete; it never fills the gap with a guess. My production app
RecipeAI made the same move: its calorie totals used to come from the model's answer and are now
summed in code.

**Diet labels follow from ingredients.** Every ingredient carries flags such as `dairy`, `gluten` or
`shellfish`, and a recipe gets a label like `vegan` only if none of its ingredients rules it out. Soy
sauce is flagged `gluten`, so the tofu stir-fry isn't gluten-free while the peanut noodles, made with
tamari, are. A test checks every label in the catalog against every ingredient. RecipeAI handles food
preferences the same way: code picks the allowed proteins from the user's categories instead of
leaving that to the prompt alone.

**Errors go back to the model.** Bad input, such as an unknown diet or recipe id, comes back as a tool
result with `isError` set, so Claude can read it and try again. The input schemas list the allowed values
for diets, meals and units, so most of these mistakes don't happen in the first place.

**The loop is careful with history.**
- Every tool call in a response runs in parallel, and all the results go back in a single message.
- Thinking blocks are passed back unchanged.
- If a question fails halfway, the conversation rolls back to where it was, so the next question still works.
- A turn limit stops runaway loops.
- A refusal comes back as a typed error, and server-side fallbacks are enabled.

**One server, three transports.** The CLI and the tests connect in-process. Desktop clients start
it over stdio. Containers serve stateless streamable HTTP, so any instance can answer any request.

**Reproducible data.** `scripts/usda/build_ingredients.py` rebuilds
`internal/nutrition/data/ingredients.json` from the USDA SR Legacy CSV download, and each row keeps its
`fdc_id`. The catalog is checked when it loads: a recipe whose ingredient can't be converted to grams
stops the program instead of producing a wrong number later.

## Project layout

```text
cmd/recipe-agent/        CLI: ask, chat, list tools, call a tool
cmd/recipe-mcp/          MCP server over stdio or streamable HTTP
internal/agent/          tool-calling loop on the Claude Messages API
internal/recipetools/    MCP tool definitions and handlers
internal/catalog/        recipes: validation, diet labels, BM25 search, scaling, shopping lists
internal/nutrition/      USDA table, unit conversion, nutrition analysis
scripts/usda/            rebuilds the nutrition table from the USDA download
```

## Tests

```sh
go test -race ./...
```

The agent tests run the full loop against an `httptest` fake of the Messages API, with the real MCP server
connected in memory. They check:
- tool results are matched to the right call ids
- parallel calls are answered in one message
- thinking blocks pass back unchanged
- history rolls back after a failure
- refusals and the turn limit are handled

CI also builds the Docker image and checks its health endpoint.

## Data

Nutrition values come from [USDA FoodData Central](https://fdc.nal.usda.gov/), SR Legacy (April 2018),
which is in the public domain. Values are per 100 g of the food as listed. Fields USDA leaves blank count as 0.
The recipes were written for this project.

## License

MIT. Built by Haykaz Sayadyan, who also makes RecipeAI for
[iOS](https://apps.apple.com/us/app/recipeai-plus/id6756966314) and
[Android](https://play.google.com/store/apps/details?id=com.homeapps.recipeai).
