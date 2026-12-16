.PHONY: build test lint run-mcp data

build:
	go build -o bin/ ./cmd/...

test:
	go test -race -cover ./...

lint:
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...

# Serve the MCP tools over streamable HTTP on :8080.
run-mcp:
	go run ./cmd/recipe-mcp -http :8080

# Rebuild the nutrition table from the USDA SR Legacy CSV download:
#   make data USDA=path/to/FoodData_Central_sr_legacy_food_csv_2018-04
data:
	python3 scripts/usda/build_ingredients.py $(USDA) > internal/nutrition/data/ingredients.json
