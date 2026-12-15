
FROM python:3.12-bookworm AS utility

COPY test/pyproject.toml /opt/testlib/test/
COPY test/python/stackql_test_tooling /opt/testlib/test/python/stackql_test_tooling

RUN python -m pip install /opt/testlib/test \
    && mkdir -p /opt/testlib/cicd/vol/srv/credentials

RUN apt-get update \
    && apt-get install -y ca-certificates openssl netcat-traditional jq dnsutils \
    && update-ca-certificates

CMD ["python", "-c", "print('Hello from testlib')"]

