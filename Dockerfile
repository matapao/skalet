# check=error=true
# Skalet on a server: the static binary on distroless, as nonroot, with no shell and no Node. It serves static apps and
# native services; an app that runs on Node needs Node beside it, which this image leaves out.
#   pnpm build:binaries linux/amd64 linux/arm64 linux/arm/7
#   docker buildx build --platform linux/amd64,linux/arm64,linux/arm/v7 --tag skalet .
#   docker run --network host --volume skalet:/skalet skalet
# The launcher binds the container's loopback only, as it does everywhere: with the host's network, that is the host's
# loopback. Without it, reach Skalet with `docker exec <container> skalet list`, install, start and the rest.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG TARGETARCH
ARG TARGETVARIANT
COPY --chmod=0555 bin/skalet-linux-${TARGETARCH}${TARGETVARIANT} /usr/local/bin/skalet
# The volume, nonroot's: Skalet makes its data folder and its account folder in it, each private, and apart.
WORKDIR /skalet
# SKALET_AS_ME: the image's user is a user of Skalet's alone, no person's, so Skalet runs as it by choice, logged.
ENV SKALET_DATA=/skalet/data SKALET_ACCOUNT_DIR=/skalet/account SKALET_AS_ME=1
VOLUME ["/skalet"]
# The door; each app's guests' listener has a port of its own from 4110 on, kept for good.
EXPOSE 4101
# nonroot (65532 in distroless), said here as well as in the base image: Skalet refuses to run as root.
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/skalet"]
CMD ["serve", "--lan"]
