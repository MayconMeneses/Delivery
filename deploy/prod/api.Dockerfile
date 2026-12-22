# Imagem da API, do migrador e do cadastro de estabelecimento. Sem sistema operacional: só os binários estáticos (Go, CGO
# desligado), compilados antes por deploy/prod/build.ps1. Nada é baixado para montar esta imagem.
# A API fala só HTTP interno (banco, OSRM, motor de rotas); por isso não precisa de certificados de AC.
# Fuso horário: os relatórios convertem a hora no banco (AT TIME ZONE), não no Go.
FROM scratch
COPY build/delivery-api build/delivery-migrate build/delivery-tenant /
USER 65534:65534
ENV DELIVERY_ADDR=:8080
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 CMD ["/delivery-api", "healthcheck"]
ENTRYPOINT ["/delivery-api"]
