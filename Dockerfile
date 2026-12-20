FROM alpine:3.21

ARG PB_ZIP_URL=https://ganigeorgiev.com/api/files/pbc_953728200/wj5ql8fugtzf3fm/pocketbase_0.43.1_linux_arm64.zip

RUN apk add --no-cache unzip ca-certificates tzdata \
    && wget -O /tmp/pb.zip "${PB_ZIP_URL}" \
    && unzip /tmp/pb.zip -d /pb/ \
    && rm /tmp/pb.zip

WORKDIR /pb

EXPOSE 8090

CMD ["/pb/pocketbase", "serve", "--http=0.0.0.0:8090"]