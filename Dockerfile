FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /sineshelf .

# Only the parts of FFmpeg that read and write sound, with networking left out: about 7 MB each instead of 100 for everything.
FROM alpine:3.22 AS ffmpeg
ARG FFMPEG=8.0.1 FFMPEG_SHA256=05ee0b03119b45c0bdb4df654b96802e909e0a752f72e4fe3794f487229e5a41
RUN apk add --no-cache build-base nasm pkgconf lame-dev opus-dev xz
WORKDIR /ff
RUN wget -qO ff.tar.xz https://ffmpeg.org/releases/ffmpeg-$FFMPEG.tar.xz && echo "$FFMPEG_SHA256  ff.tar.xz" | sha256sum -c - && tar xJf ff.tar.xz --strip-components=1
RUN ./configure --prefix=/out --disable-everything --disable-autodetect --disable-network --disable-doc --disable-ffplay --disable-avdevice --disable-swscale --disable-debug \
  --enable-gpl --enable-version3 --enable-libmp3lame --enable-libopus \
  --enable-decoder='aac,aac_latm,ac3,eac3,alac,als,amrnb,amrwb,ape,atrac1,atrac3,atrac3al,atrac3p,atrac3pal,atrac9,cook,dca,dsd_lsbf,dsd_lsbf_planar,dsd_msbf,dsd_msbf_planar,dss_sp,flac,g723_1,g729,gsm,gsm_ms,ilbc,mace3,mace6,mp1,mp2,mp3,mp3float,mpc7,mpc8,nellymoser,opus,qcelp,qdm2,ra_144,ra_288,shorten,sipr,speex,tak,truespeech,tta,vorbis,wavpack,wmalossless,wmapro,wmav1,wmav2,wmavoice,pcm_*,adpcm_*' \
  --enable-demuxer='aac,ac3,act,aiff,amr,amrnb,amrwb,ape,asf,au,avi,caf,dsf,dss,dts,eac3,flac,g729,gsm,iff,matroska,mov,mp3,mpc,mpc8,oma,ogg,rm,shorten,sox,tak,tta,voc,w64,wav,wv,pcm_*' \
  --enable-parser='aac,aac_latm,ac3,amr,dca,flac,g723_1,g729,gsm,mpegaudio,opus,sipr,tak,vorbis' \
  --enable-encoder='libmp3lame,pcm_*' --enable-muxer='mp3,wav,hash,null,pcm_*' --enable-filter='aresample,aformat,anull,atrim,pan' --enable-protocol=file,pipe || (tail -30 ffbuild/config.log; exit 1); \
  make -j"$(nproc)" >/dev/null && make install >/dev/null && strip /out/bin/ffmpeg /out/bin/ffprobe && ls -l /out/bin

FROM alpine:3.22
RUN apk add --no-cache lame-libs opus su-exec
COPY --from=ffmpeg /out/bin/ffmpeg /out/bin/ffprobe /usr/local/bin/
COPY --from=build /sineshelf /usr/local/bin/sineshelf
COPY entrypoint.sh /entrypoint.sh
ARG VERSION
LABEL org.opencontainers.image.title="SineShelf" org.opencontainers.image.description="Play, label and file a folder of audio recordings" org.opencontainers.image.source="https://github.com/au12/SineShelf" org.opencontainers.image.licenses="MIT" org.opencontainers.image.version="$VERSION"
ENV PORT=7463 PUID=99 PGID=100
EXPOSE 7463
VOLUME /data
HEALTHCHECK --interval=60s --timeout=5s --start-period=20s CMD ["sineshelf", "health"]
ENTRYPOINT ["/entrypoint.sh"]
