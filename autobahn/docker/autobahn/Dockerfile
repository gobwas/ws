# Use the upstream Autobahn|Testsuite image, pinned by version so that CI runs
# are reproducible; bump it deliberately.
FROM crossbario/autobahn-testsuite:25.10.1

# The suite keeps the wire log of every case in memory until the very end, and
# by default PyPy lets the heap grow 1.82 times between major collections, which
# gets the container killed on CI. Collect more often instead.
ENV PYPY_GC_MAJOR_COLLECT=1.2

VOLUME /config
VOLUME /report

WORKDIR /
EXPOSE 9001 9001

CMD ["wstest", "--mode", "fuzzingclient", "--spec", "/config/fuzzingclient.json"]
