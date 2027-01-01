FROM alpine:3.23 AS compiler
RUN apk add --no-cache cmake g++ make curl
WORKDIR /src
ARG AVX2=ON
RUN curl --fail --location --retry 3 --max-time 180 -o source.tgz https://codeload.github.com/ggml-org/whisper.cpp/tar.gz/refs/tags/v1.9.6 \
 && echo '7ab15dc88022d2425ad94dcffd8abbf1b6d7018089b4e48d6b40780738e0b445  source.tgz' | sha256sum -c - \
 && tar xzf source.tgz --strip-components=1 \
 && cmake -S . -B build -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
    -DGGML_NATIVE=OFF -DGGML_AVX2=$AVX2 -DGGML_FMA=$AVX2 -DGGML_BMI2=OFF -DGGML_OPENMP=OFF -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF \
 && cmake --build build --target whisper-cli -j2 \
 && strip build/bin/whisper-cli

FROM alpine:3.23 AS weights
RUN apk add --no-cache curl
ARG MODEL=base
RUN case "$MODEL" in \
    base) sha=60ed5bc3dd14eea856493d334349b405782ddcaf0028d4b5df4088345fba2efe ;; \
    small) sha=1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b ;; \
    *) exit 1 ;; esac \
 && curl --fail --location --retry 3 --max-time 480 -o /model.bin "https://huggingface.co/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-$MODEL.bin" \
 && echo "$sha  /model.bin" | sha256sum -c -

FROM python:3.13-alpine3.23
RUN apk add --no-cache libstdc++
WORKDIR /app
COPY --from=compiler /src/build/bin/whisper-cli /usr/local/bin/
COPY --from=compiler /src/LICENSE ./whisper.cpp-LICENSE
COPY --from=weights /model.bin /model.bin
COPY worker.py Whisper-LICENSE ./
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=3s --retries=3 CMD ["python","-B","-c","import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/health',timeout=2).read()"]
CMD ["python","-B","worker.py"]
