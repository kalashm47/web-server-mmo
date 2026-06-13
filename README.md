# MMO Server

A scalable MMO game server built with Go microservices.

## Project Structure

- /cmd - Entry points for each microservice
- /internal - Private application code
- /sql - Database migration scripts
- /scripts - Utility scripts
- /configs - Configuration files
- /deployments - Docker and deployment configs
- /docs - Project documentation

## Services

- Gateway - WebSocket + HTTP entry point
- Player Service - Player management
- World Service - Game state and maps
- Combat Service - Combat calculations
- Chat Service - Chat system

## Quick Start

```bash
# Install dependencies
go mod tidy

# Run with docker-compose
docker-compose -f deployments/docker-compose.yaml up

# Run individual service
go run cmd/gateway/main.go
```

## Development

- Go 1.21+
- PostgreSQL 15+
- Redis 7+
- Docker & Docker Compose
