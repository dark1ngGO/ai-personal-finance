FROM node:24.24.0-bookworm-slim@sha256:115c0283a4266dd3efe6c0cd3841738842d8fd66fb8b4fd2eebbaee2ff7d27b8 AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY index.html tsconfig.json ./
COPY src ./src
RUN npm run build

FROM nginx:1.30.9-alpine3.24-slim@sha256:2192246648c6f5e77d39051cc572201eca0eb006a4bad0347eeab4768415b682
RUN ! awk -F: '$3 == 65531 || $1 == "financeproxy" { found = 1 } END { exit !found }' /etc/group \
    && addgroup -g 65531 financeproxy \
    && addgroup nginx financeproxy \
    && mkdir -p /run/finance-proxy \
    && chown 65532:65531 /run/finance-proxy \
    && chmod 2750 /run/finance-proxy \
    && grep -q '/run/nginx.pid' /etc/nginx/nginx.conf \
    && sed -i 's@/run/nginx.pid@/tmp/nginx.pid@' /etc/nginx/nginx.conf
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
