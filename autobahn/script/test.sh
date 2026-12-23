#!/bin/bash

FOLLOW_LOGS=0

# By default the suite is the client and tests the server; --client swaps them.
CLIENT=0

# Build the server image with the same Go version as the host (e.g. the CI
# matrix entry). GO_VERSION may be set explicitly to override it.
GO_VERSION="${GO_VERSION:-$(go env GOVERSION 2>/dev/null | sed 's/^go//')}"
SERVER_BUILD_ARGS=()
if [[ -n "$GO_VERSION" ]]; then
	SERVER_BUILD_ARGS+=(--build-arg "GO_VERSION=$GO_VERSION")
fi

while [[ $# -gt 0 ]]; do
	key="$1"
	case $key in
		--network)
		NETWORK="$2"
		shift
		;;

		--build)
		case "$2" in
			autobahn)
				docker build . --file autobahn/docker/autobahn/Dockerfile --tag ws-autobahn || exit 1
				shift
			;;
			server)
				docker build . --file autobahn/docker/server/Dockerfile --tag ws-server "${SERVER_BUILD_ARGS[@]}" || exit 1
				shift
			;;
			*)
				docker build . --file autobahn/docker/autobahn/Dockerfile --tag ws-autobahn || exit 1
				docker build . --file autobahn/docker/server/Dockerfile --tag ws-server "${SERVER_BUILD_ARGS[@]}" || exit 1
			;;
		esac
		;;

		--run)
		docker run \
			--interactive \
			--tty \
			${@:2}
		exit $?
		;;

		--follow-logs)
		FOLLOW_LOGS=1
		;;

		--client)
		CLIENT=1
		;;
	esac
	shift
done

with_prefix() {
	local p="$1"
	shift
	
	local out=$(mktemp -u ws.fifo.out.XXXX)
	local err=$(mktemp -u ws.fifo.err.XXXX)
	mkfifo $out $err
	if [ $? -ne 0 ]; then
		exit 1
	fi
	
	# Start two background sed processes.
	sed "s/^/$p/" <$out &
	sed "s/^/$p/" <$err >&2 &
	
	# Run the program
	"$@" >$out 2>$err
	rm $out $err
}

random=$(xxd -l 4 -p /dev/random)
server="${random}_ws-server"
autobahn="${random}_ws-autobahn"

network="ws-network-$random"
docker network create --driver bridge "$network"
if [ $? -ne 0 ]; then
	exit 1
fi

cleanup() {
	# A container may have never started; ignore that.
	docker rm "$server" >/dev/null 2>&1
	docker rm "$autobahn" >/dev/null 2>&1
	docker network rm "$network"
}

# The client side ends the run: its container is the one to wait for. Empty
# commands run the default ones of the images.
if [[ $CLIENT -eq 1 ]]; then
	client="$server"
	report="autobahn/report/client/index.json"
	server_cmd=(./autobahn.test -test.coverprofile /report/client.coverage -connect ws://ws-autobahn:9001)
	autobahn_cmd=(wstest --mode fuzzingserver --webport 0 --spec /config/fuzzingserver.json)
else
	client="$autobahn"
	report="autobahn/report/index.json"
	server_cmd=()
	autobahn_cmd=()
fi

docker run \
	--interactive \
	--tty \
	--detach \
	--network="$network" \
	--network-alias="ws-server" \
	-v $(pwd)/autobahn/report:/report \
	--name="$server" \
	"ws-server" "${server_cmd[@]}" || { cleanup; exit 1; }

docker run \
	--interactive \
	--tty \
	--detach \
	--network="$network" \
	--network-alias="ws-autobahn" \
	-v $(pwd)/autobahn/config:/config \
	-v $(pwd)/autobahn/report:/report \
	--name="$autobahn" \
	"ws-autobahn" "${autobahn_cmd[@]}" || { cleanup; exit 1; }


if [[ $FOLLOW_LOGS -eq 1 ]]; then
	(with_prefix "$(tput setaf 3)[ws-autobahn]: $(tput sgr0)" docker logs --follow "$autobahn")&
	(with_prefix "$(tput setaf 5)[ws-server]:   $(tput sgr0)" docker logs --follow "$server")&
fi

trap ctrl_c INT
ctrl_c () {
	echo "SIGINT received; cleaning up"
	docker kill --signal INT "$autobahn" >/dev/null
	docker kill --signal INT "$server" >/dev/null
	cleanup
	exit 130
} 

# docker wait prints the exit status of the container; keep it. The suite
# writes its whole report only at the very end, so a crash leaves nothing
# behind but these logs: show them, the --follow readers above may have
# been cut off before the end.
code=$(docker wait "$client")
if [[ $CLIENT -eq 1 ]]; then
	docker stop "$autobahn" >/dev/null
else
	docker stop "$server" >/dev/null
fi
if [ "$code" -ne 0 ] || [ ! -f "$report" ]; then
	echo "autobahn suite exited with status $code, report index: $(ls "$report" 2>&1)" >&2
	# Exit status 137 only says SIGKILL; these say whether the kernel sent it
	# for memory. free and dmesg exist on the Linux CI runner only.
	docker inspect -f "container: OOMKilled={{.State.OOMKilled}} exit={{.State.ExitCode}}" "$autobahn" >&2
	command -v free >/dev/null && free -m >&2
	sudo -n dmesg 2>/dev/null | grep -i -E "killed process|out of memory" | tail -5 >&2
	echo "--- last 100 lines of the suite log:" >&2
	docker logs --tail 100 "$client" >&2 2>&1
	cleanup
	exit 1
fi

cleanup
