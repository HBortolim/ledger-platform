# services/wallet-service/Makefile

.PHONY: build test lint fmt clean

build:
	./mvnw -q -DskipTests package

test:
	./mvnw -q verify

lint:
	./mvnw -q spotless:check

fmt:
	./mvnw -q spotless:apply

clean:
	./mvnw -q clean
