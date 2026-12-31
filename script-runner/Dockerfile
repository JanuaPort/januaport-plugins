# Ein Image für vier dauerhafte Dienste (apphost optional) und Volume-Init:
# vermittler, Sandbox (Wächter + Python), abholer, apphost und init-libs. Welcher Dienst läuft,
# entscheidet der Unterbefehl in docker-compose.yml.
#
# Alle drei Basis-Images sind per Digest gepinnt (Index-Digest, gültig für jede
# Architektur). Ein Wechsel ist eine bewusste Änderung mit Changelog-Eintrag.
#
# Der Rust-Wächter (JanuaPort/januaport#1923) entsteht in einem eigenen Stage und
# kommt als genau eine Datei ins Image: /usr/local/bin/jnpt-waechter. Welcher
# Wächter in der Sandbox läuft, entscheidet der Schalter `sandbox go|rs` in
# docker-compose.yml; ohne Einstellung läuft der Go-Wächter.

FROM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# docker-compose.yml ist die eingebettete Vorlage von `compose` (#2346).
COPY main.go sandbox.go compose.go docker-compose.yml ./
COPY internal ./internal
# Statisch, ohne CGO: dasselbe Binary läuft in allen Diensten, auch im Init.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/script-runner .

# Rust-Wächter: Toolchain und Version stehen in waechter-rs/rust-toolchain.toml und
# hier (ein Test prüft, dass beide gleich sind). Statisch gegen musl, damit das
# Binary von der glibc des Laufzeit-Images unabhängig ist; --locked verlangt den
# eingecheckten Cargo.lock, cargo-deny läuft in der CI und in der Release-Strecke.
FROM rust:1.97.0@sha256:b92b8c8574f8f3b207fcb0912fb3e2de4041580b5934d90312d53938c9a038a9 AS rust-waechter
ENV RUSTUP_TOOLCHAIN=1.97.0
WORKDIR /src
COPY waechter-rs/Cargo.toml waechter-rs/Cargo.lock waechter-rs/rust-toolchain.toml ./
COPY waechter-rs/src ./src
RUN set -eu; \
    case "$(uname -m)" in \
      x86_64) target=x86_64-unknown-linux-musl ;; \
      aarch64) target=aarch64-unknown-linux-musl ;; \
      *) echo "Architektur nicht unterstützt: $(uname -m)" >&2; exit 1 ;; \
    esac; \
    test "$(rustc --version | cut -d' ' -f2)" = "$RUSTUP_TOOLCHAIN"; \
    rustup target add "$target"; \
    RUSTFLAGS="--remap-path-prefix=/src=. --remap-path-prefix=/usr/local/cargo=cargo" \
      cargo build --release --locked --target "$target"; \
    install -D -m 0755 "target/$target/release/jnpt-waechter" /out/jnpt-waechter

FROM python:3.12-slim@sha256:5b5fe805d367f8f5a359ded6ab2652b7f9a206453ee6ee789c0045ba6ec15016
# git (Debian-Build, SHA-1 über sha1dc) und der ssh-Client für den abholer.
# pip und ensurepip werden entfernt: im Lauf gibt es keine Installation (R12).
# Nutzer ohne Login: 65532 für vermittler und abholer (Eigentümer der
# Plugin-Ordner auf dem Host), 64001 bis 65000 für die Sandboxen der Plätze 1
# bis 1000 (JanuaPort/januaport#2346, SEC N1) und 65533 für die Compose bis
# 1.6.0 mit neuem Image. Jeder Platz hat eine eigene UID, damit kein Lauf
# Prozesse oder Dateien eines anderen anfassen kann; alle mit Heimat /work,
# damit sich Skripte überall gleich verhalten. Die Einträge entstehen mit awk in
# einem Zug (992-mal useradd dauerte spürbar länger). /libs ist der
# Einhängepunkt des Volumes mit den entpackten Python-Bibliotheken
# (JanuaPort/januaport#1041). #1096: Nur ready wird in die Sandbox gemountet,
# staging bleibt privat. Der volle Mount im Init übernimmt Eigentümer 65532;
# init-libs stellt beide Ordner vor dem Sandbox-Start her. Subpath-Mounts
# belegen das Volume nicht vor; in der Sandbox ist zusätzlich nocopy Pflicht.
# `upgrade` zieht Debian-Sicherheitsfixes auch für Pakete der Basisschicht
# (liblzma5, gnutls, …): Der gepinnte Digest friert sie sonst ein, und ein
# Neubau nach einem Trivy-Fund mit Fix änderte nichts (JanuaPort/januaport#1057).
RUN apt-get update \
 && apt-get upgrade -y --no-install-recommends \
 && apt-get install -y --no-install-recommends git openssh-client \
 && rm -rf /var/lib/apt/lists/* \
 && rm -rf /usr/local/lib/python3.12/ensurepip \
           /usr/local/lib/python3.12/site-packages/pip \
           /usr/local/lib/python3.12/site-packages/pip-* \
           /usr/local/bin/pip /usr/local/bin/pip3 /usr/local/bin/pip3.12 \
 && groupadd -g 65532 scriptrunner && useradd -u 65532 -g 65532 -M -d /nonexistent -s /usr/sbin/nologin scriptrunner \
 && groupadd -g 65533 sandbox && useradd -u 65533 -g 65533 -M -d /work -s /usr/sbin/nologin sandbox \
 && awk 'BEGIN{for(u=64001;u<=65000;u++) printf "sandbox-%d:x:%d:%d::/work:/usr/sbin/nologin\n",u,u,u}' >> /etc/passwd \
 && awk 'BEGIN{for(u=64001;u<=65000;u++) printf "sandbox-%d:x:%d:\n",u,u}' >> /etc/group \
 && install -d -o 65532 -g 65532 -m 0755 /run/script-runner /var/lib/script-runner /libs /libs/ready \
 && install -d -o 65532 -g 65532 -m 0700 /libs/staging
COPY --from=build /out/script-runner /usr/local/bin/script-runner
COPY --chmod=0755 --from=rust-waechter /out/jnpt-waechter /usr/local/bin/jnpt-waechter
COPY sandbox/bootstrap.py /usr/local/lib/script-runner/bootstrap.py
ENTRYPOINT ["/usr/local/bin/script-runner"]
