#!/bin/sh
# Demo entrypoint. Fusion exits after FUSION_DEMO_TTL seconds; the Machine's
# "always" restart policy brings it back with a fresh rootfs (Fly resets it on
# every start), so each run starts from an empty database. The image is
# alpine, so only busybox tools are available here.
set -eu

API=http://127.0.0.1:8080/api
DEMO_DIR=$(dirname "$0")

seed() {
	until wget -q -O /dev/null "$API/auth/methods"; do sleep 1; done

	# busybox wget has no cookie jar: lift the session cookie from the login
	# response headers and send it back by hand.
	cookie=$(wget -S -O /dev/null \
		--header 'Content-Type: application/json' \
		--post-data "{\"password\":\"$FUSION_PASSWORD\"}" \
		"$API/sessions" 2>&1 | sed -n 's/.*Set-Cookie: \(session=[^;]*\).*/\1/p')
	if [ -z "$cookie" ]; then
		echo "demo seed: login failed" >&2
		return 1
	fi

	# The fresh database only has "Default" (id 1), so these get ids 2-4,
	# which feeds.json relies on.
	for group in Engineering Blogs Comics; do
		wget -q -O /dev/null --header "Cookie: $cookie" \
			--header 'Content-Type: application/json' \
			--post-data "{\"name\":\"$group\"}" "$API/groups"
	done

	wget -q -O - --header "Cookie: $cookie" \
		--header 'Content-Type: application/json' \
		--post-file "$DEMO_DIR/feeds.json" "$API/feeds/batch"
	echo
}

seed &
exec timeout "${FUSION_DEMO_TTL:-3600}" ./fusion
