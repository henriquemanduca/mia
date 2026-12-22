FROM alpine:3.25

ARG PB_VERSION=0.43.3
ARG TARGETARCH

RUN set -eux \
    && apk add --no-cache unzip ca-certificates tzdata \
    && apk add --no-cache --virtual .build-deps curl \
    && ARCH="${TARGETARCH:-$(apk --print-arch | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/' -e 's/armv7/armv7/')}" \
    && PB_FILE="pocketbase_${PB_VERSION}_linux_${ARCH}.zip" \
    && PB_BASE_URL="https://ganigeorgiev.com/meta/pocketbase/pocketbase/download/v${PB_VERSION}" \
    && curl -fsSL -o "/tmp/${PB_FILE}" "${PB_BASE_URL}/${PB_FILE}" \
    && curl -fsSL -o /tmp/checksums.txt "${PB_BASE_URL}/checksums.txt" \
    && (cd /tmp && tr -d '\r' < checksums.txt | grep "  ${PB_FILE}\$" | sha256sum -c -) \
    && unzip "/tmp/${PB_FILE}" -d /pb/ \
    && rm -f "/tmp/${PB_FILE}" /tmp/checksums.txt \
    && apk del .build-deps

WORKDIR /pb

EXPOSE 8090

CMD ["/pb/pocketbase", "serve", "--http=0.0.0.0:8090"]
