package internal

import (
	"github.com/codecrafters-io/tester-utils/tester_definition"
)

var testerDefinition = tester_definition.TesterDefinition{
	AntiCheatTestCases: []tester_definition.TestCase{},
	ExecutableFileName: "your_program.sh",
	TestCases: []tester_definition.TestCase{
		{Slug: "jg4", TestFunc: testRespondToAPing},
		{Slug: "pf5", TestFunc: testCorrelateRequestsAndRejectUnknownMethods},
		{Slug: "oo5", TestFunc: testRejectMalformedMessages},
		{Slug: "vj2", TestFunc: testCompleteTheInitializeHandshake},
		{Slug: "ar5", TestFunc: testListTools},
		{Slug: "iw6", TestFunc: testCallATool},
		{Slug: "hq2", TestFunc: testSearchTheSharedFolder},
		{Slug: "pv8", TestFunc: testRejectRequestsBeforeInitialization},
		{Slug: "nj4", TestFunc: testRejectBrokenToolCalls},
		{Slug: "qx3", TestFunc: testValidateToolArguments},
		{Slug: "fy9", TestFunc: testListAndReadResources},
		{Slug: "wr1", TestFunc: testServeAPromptTemplate},
	},
}
