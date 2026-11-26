FROM maven:3.9-eclipse-temurin-17 AS build
WORKDIR /app
COPY pom.xml .
RUN mvn -q dependency:go-offline
COPY src ./src
RUN mvn -q package -DskipTests

FROM eclipse-temurin:17-jre-jammy
WORKDIR /app
COPY --from=build /app/target/auth-api-1.0.0.jar app.jar
ENV DB_PATH=/app/data/auth.db

EXPOSE 8001
CMD ["java", "-Dserver.port=8001", "-jar", "app.jar"]