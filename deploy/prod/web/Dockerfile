# Proxy HTTPS com o painel dentro: a versão do painel no ar é sempre a de um commit.
# O painel é compilado antes por deploy/prod/build.ps1 (cópia em web/dist).
FROM caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
# A cópia perde a permissão especial de abrir portas abaixo de 1024, que impediria rodar sem privilégios;
# não faz falta: dentro do contêiner as portas são 8080 e 8443.
RUN cp /usr/bin/caddy /usr/local/bin/caddy && rm /usr/bin/caddy \
 && mkdir -p /data /config && chown -R 65534:65534 /data /config
COPY Caddyfile /etc/caddy/Caddyfile
COPY dist /srv
USER 65534:65534
EXPOSE 8080 8443
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8081/"]
CMD ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
