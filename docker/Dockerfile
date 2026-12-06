# The minor-version tag, not a patch or digest pin: each release build then
# picks up Alpine's security fixes (and trivy scans the result).
FROM alpine:3.25

ARG EXECUTABLE
ENV EXECUTABLE=${EXECUTABLE}

RUN apk add --no-cache ca-certificates \
                       e2fsprogs \
                       findmnt \
                       xfsprogs \
                       xfsprogs-extra \
                       blkid \
                       e2fsprogs-extra

COPY ${EXECUTABLE} /bin/

# No USER: the image runs as root by default because the node plugin must
# (it formats and mounts block devices). The chart runs the controller as an
# unprivileged user through its pod securityContext.

# sh expands $EXECUTABLE. "--" becomes $0, so the container's args are
# passed on to the executable as "$@".
ENTRYPOINT [ "sh", "-c", "exec /bin/$EXECUTABLE \"$@\"", "--" ]