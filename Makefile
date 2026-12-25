.PHONY: release build test test_with_pass_all record_fixtures copy_course_file update_tester_utils

current_version_number := $(shell git tag --list "v*" | sort -V | tail -n 1 | cut -c 2-)
next_version_number := $(shell echo $$(($(current_version_number)+1)))

release:
	git tag v$(next_version_number)
	git push origin main v$(next_version_number)

build:
	go build -o dist/main.out ./cmd/tester

test:
	go test -count=1 -v ./internal/...

test_with_pass_all: build
	CODECRAFTERS_REPOSITORY_DIR=$(shell pwd)/internal/test_helpers/pass_all \
	CODECRAFTERS_TEST_CASES_JSON='[{"slug":"jg4","tester_log_prefix":"stage-1","title":"Stage #1: Respond to a ping"},{"slug":"pf5","tester_log_prefix":"stage-2","title":"Stage #2: Correlate requests and reject unknown methods"},{"slug":"oo5","tester_log_prefix":"stage-3","title":"Stage #3: Reject malformed messages"},{"slug":"vj2","tester_log_prefix":"stage-4","title":"Stage #4: Complete the initialize handshake"},{"slug":"ar5","tester_log_prefix":"stage-5","title":"Stage #5: List tools"},{"slug":"iw6","tester_log_prefix":"stage-6","title":"Stage #6: Call a tool"},{"slug":"hq2","tester_log_prefix":"stage-7","title":"Stage #7: Search the shared folder"},{"slug":"pv8","tester_log_prefix":"stage-8","title":"Stage #8: Reject requests before initialization"},{"slug":"nj4","tester_log_prefix":"stage-9","title":"Stage #9: Reject broken tool calls"},{"slug":"qx3","tester_log_prefix":"stage-10","title":"Stage #10: Validate tool arguments"},{"slug":"fy9","tester_log_prefix":"stage-11","title":"Stage #11: List and read resources"},{"slug":"wr1","tester_log_prefix":"stage-12","title":"Stage #12: Serve a prompt template"}]' \
	$(shell pwd)/dist/main.out

record_fixtures:
	CODECRAFTERS_RECORD_FIXTURES=true make test

copy_course_file:
	cp ../build-your-own-mcp-server/course-definition.yml internal/test_helpers/course_definition.yml

update_tester_utils:
	go get -u github.com/codecrafters-io/tester-utils
