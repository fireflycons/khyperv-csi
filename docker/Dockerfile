FROM alpine:3.22

ARG EXECUTABLE
ENV EXECUTABLE=${EXECUTABLE}

RUN apk add --no-cache ca-certificates \
                       e2fsprogs \
                       findmnt \
                       xfsprogs \
                       xfsprogs-extra \
                       blkid \
                       e2fsprogs-extra

ADD ${EXECUTABLE} /bin/

# sh expands $EXECUTABLE. "--" becomes $0, so the container's args are
# passed on to the executable as "$@".
ENTRYPOINT [ "sh", "-c", "exec /bin/$EXECUTABLE \"$@\"", "--" ]