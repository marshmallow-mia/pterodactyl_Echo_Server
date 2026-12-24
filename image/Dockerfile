# Echo VR server image for Pterodactyl/Pelican: the evr-docker base image
# (Echo-RS and evr-supervisor) plus the Wings entrypoint.
ARG BASE=ghcr.io/marshmallow-mia/echovr-server:edge
FROM ${BASE}
COPY image/entrypoint.sh /entrypoint.sh
COPY LICENSE /usr/share/doc/evr-ptero/LICENSE
ENTRYPOINT ["/usr/bin/tini", "--", "/bin/bash", "/entrypoint.sh"]
