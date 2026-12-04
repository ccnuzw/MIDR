FROM node:22-bookworm-slim AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY tsconfig.json ./
COPY src ./src
COPY tests ./tests
RUN npm test && npm prune --omit=dev

FROM node:22-bookworm-slim
ENV NODE_ENV=production AGENT_HOST=0.0.0.0 AGENT_DB_PATH=/var/lib/midr-agent/agent.sqlite
WORKDIR /app
RUN install -d -o node -g node /var/lib/midr-agent
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/dist ./dist
COPY package.json ./
USER node
EXPOSE 8090
CMD ["node", "--disable-warning=ExperimentalWarning", "dist/server.js"]
