# Build stage: install dev dependencies (TypeScript) and compile src/ to dist/.
FROM node:24-alpine AS build
WORKDIR /app
# Dependencies first: this layer stays cached until package.json/package-lock.json change.
COPY package.json package-lock.json ./
RUN npm ci
COPY tsconfig.json ./
COPY src ./src
RUN npm run build

# Runtime stage: Node and the compiled JavaScript only. No runtime npm dependencies, so no node_modules.
FROM node:24-alpine
WORKDIR /app
ENV NODE_ENV=production
COPY --from=build /app/package.json ./
COPY --from=build /app/dist ./dist
EXPOSE 3000
USER 65532:65532
ENTRYPOINT ["node", "dist/server.js"]
