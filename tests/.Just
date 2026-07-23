test-kit-extensions:
    cd ./tests && \
    for f in $(ls | grep test); do \
        cd "${f}" && pytest --full-trace || true; \
    done
