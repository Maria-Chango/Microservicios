FROM node:20-slim

WORKDIR /app
COPY package*.json ./
RUN npm install --omit=dev

COPY server.js .
ENV DB_PATH=/app/data/products.db

EXPOSE 8003
CMD ["npm", "start"]