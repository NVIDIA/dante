[group('kit')]
[working-directory: './src/kit-apps/kit-debug-app/tools/containers/test']
containers-test:
  go test -count=1 -v ./...

[group('kit')]
containers-test-all: containers-test

[group('kit')]
[working-directory: './src/kit-apps/kit-debug-app/tools/containers']
containers-test-docker-build kit_image='dante-kit-app:latest' image_tag='dante-kit-app:envoy-test':
  docker build -f Dockerfile.envoy --build-arg KIT_IMAGE={{kit_image}} -t {{image_tag}} .
