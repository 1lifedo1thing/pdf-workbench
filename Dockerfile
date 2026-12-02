FROM golang:1.27.3-bookworm AS build
WORKDIR /src
COPY . .
RUN make build
FROM debian:bookworm-slim
COPY --from=build /src/dist/pdfworkbench /usr/local/bin/pdfworkbench
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["pdfworkbench","serve","-listen","0.0.0.0:8080"]
