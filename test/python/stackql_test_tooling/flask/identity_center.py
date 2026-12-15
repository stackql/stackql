"""Local IAM Identity Center and SigV4-protected EC2 fixture."""
import time

from flask import Flask, jsonify, request

from .sts import STSFixture


def create_app(state):
    app = Flask(__name__)

    @app.post("/client/register")
    def register():
        state.calls.append("register")
        data = request.get_json()
        assert data["clientType"] == "public"
        assert data["scopes"] == ["sso:account:access"]
        return jsonify(clientId="fixture-client", clientSecret="FIXTURE_CLIENT_SECRET",
                       clientSecretExpiresAt=int(time.time()) + 3600)

    @app.post("/device_authorization")
    def authorize():
        state.calls.append("authorize")
        data = request.get_json()
        assert data["clientId"] == "fixture-client"
        assert data["clientSecret"] == "FIXTURE_CLIENT_SECRET"
        assert data["startUrl"] == "https://example.awsapps.com/start"
        return jsonify(deviceCode="FIXTURE_DEVICE", userCode="TEST-CODE",
                       verificationUri="https://example.awsapps.com/verify", interval=1, expiresIn=30)

    @app.post("/token")
    def token():
        data = request.get_json()
        assert data["clientId"] == "fixture-client"
        assert data["clientSecret"] == "FIXTURE_CLIENT_SECRET"
        if data["grantType"] == "refresh_token":
            state.calls.append("refresh")
            assert data["refreshToken"] == "FIXTURE_REFRESH"
            if state.mode == "rejected refresh":
                return jsonify(error="invalid_grant", error_description="FIXTURE_REFRESH"), 400
            return jsonify(accessToken="FIXTURE_REFRESHED_ACCESS", expiresIn=3600)
        assert data["grantType"] == "urn:ietf:params:oauth:grant-type:device_code"
        assert data["deviceCode"] == "FIXTURE_DEVICE"
        state.calls.append("poll")
        if state.mode in ("access_denied", "expired_token"):
            return jsonify(error=state.mode, error_description="FIXTURE_DEVICE"), 400
        if state.mode == "pending" and state.calls.count("poll") == 1:
            return jsonify(error="authorization_pending"), 400
        expiry = 1 if state.mode in ("refresh", "rejected refresh") else 3600
        return jsonify(accessToken="FIXTURE_ACCESS", refreshToken="FIXTURE_REFRESH", expiresIn=expiry)

    @app.get("/federation/credentials")
    def credentials():
        account, role = request.args["account_id"], request.args["role_name"]
        bearer = request.environ["identity_center.bearer"]
        assert (account, role) in {("123456789012", "Viewer"), ("210987654321", "Operator")}
        assert bearer == ("FIXTURE_REFRESHED_ACCESS" if "refresh" in state.calls else "FIXTURE_ACCESS")
        state.calls.append(("portal", account, role, bearer))
        if state.mode == "portal denial":
            return jsonify(message="FIXTURE_ACCESS"), 403
        n = len(state.issued) + 1
        key, secret, token_value = f"FIXTURE_KEY{n}", f"FIXTURE_SECRET{n}", f"FIXTURE_SESSION{n}"
        state.issued[key] = (key, secret, token_value)
        # The first result crosses Omni's early refresh window by construction.
        short = n == 1 and state.mode in ("role expiry", "refresh", "rejected refresh")
        return jsonify(roleCredentials=dict(accessKeyId=key, secretAccessKey=secret, sessionToken=token_value,
                                            expiration=int((time.time() + (40 if short else 3600)) * 1000)))

    @app.get("/instances")
    def instances():
        key = request.headers.get("Authorization", "").partition("Credential=")[2].split("/")[0]
        assert key in state.issued
        STSFixture.verify_signature(request, state.issued[key], "ap-southeast-2", "ec2")
        state.calls.append(("ec2", key))
        if key == "FIXTURE_KEY1" and state.mode in ("refresh", "rejected refresh"):
            # Ensure the fixture access token has expired when the next statement runs.
            time.sleep(1.1)
        return jsonify([{"id": "i-fixture"}])

    return app
