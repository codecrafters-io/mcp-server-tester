import json
import os
import sys

PROTOCOL_VERSION = "2025-11-25"

PARSE_ERROR = -32700
INVALID_REQUEST = -32600
METHOD_NOT_FOUND = -32601
INVALID_PARAMS = -32602
INTERNAL_ERROR = -32603
RESOURCE_NOT_FOUND = -32002

TOOLS = [
    {
        "name": "read_text_file",
        "description": "Read the text of a file in the shared folder.",
        "inputSchema": {
            "type": "object",
            "properties": {
                "path": {"type": "string", "description": "The file's path, relative to the shared folder."},
            },
            "required": ["path"],
        },
    },
    {
        "name": "find_in_files",
        "description": "Find every line in the shared folder's files that contains a string.",
        "inputSchema": {
            "type": "object",
            "properties": {
                "query": {"type": "string", "description": "The text to look for. Case-sensitive."},
            },
            "required": ["query"],
        },
    },
]

PROMPTS = [
    {
        "name": "summarize_file",
        "description": "Summarize a file in the shared folder.",
        "arguments": [
            {"name": "path", "description": "The file's path, relative to the shared folder.", "required": True},
        ],
    },
]

JSON_TYPES = {"string": str, "object": dict, "array": list, "boolean": bool}


class RPCError(Exception):
    def __init__(self, code, message):
        super().__init__(message)
        self.code = code
        self.message = message


class ToolError(Exception):
    pass


def send(message):
    sys.stdout.write(json.dumps(message) + "\n")
    sys.stdout.flush()


def send_error(request_id, code, message):
    response = {"jsonrpc": "2.0"}
    # MCP doesn't allow a null id, so an error without one leaves it out.
    if request_id is not None:
        response["id"] = request_id
    response["error"] = {"code": code, "message": message}
    send(response)


def validate_arguments(schema, arguments):
    problems = []
    for name in schema.get("required", []):
        if name not in arguments:
            problems.append(f"Missing required argument: {name}")
    for name, value in arguments.items():
        expected_type = schema["properties"].get(name, {}).get("type")
        if expected_type in JSON_TYPES and not isinstance(value, JSON_TYPES[expected_type]):
            problems.append(f"Argument {name} must be a {expected_type}")
    return problems


class Server:
    def __init__(self, root):
        self.root = os.path.realpath(root)
        self.answered_initialize = False
        self.initialized = False
        self.methods = {
            "ping": self.ping,
            "initialize": self.initialize,
            "tools/list": self.list_tools,
            "tools/call": self.call_tool,
            "resources/list": self.list_resources,
            "resources/read": self.read_resource,
            "prompts/list": self.list_prompts,
            "prompts/get": self.get_prompt,
        }
        self.tools = {
            "read_text_file": self.read_text_file,
            "find_in_files": self.find_in_files,
        }

    def handle_line(self, line):
        try:
            message = json.loads(line)
        except json.JSONDecodeError:
            send_error(None, PARSE_ERROR, "Parse error")
            return

        if not isinstance(message, dict):
            send_error(None, INVALID_REQUEST, "Invalid Request: expected a JSON object")
            return

        request_id = message.get("id")
        if not isinstance(request_id, (str, int)) or isinstance(request_id, bool):
            request_id = None

        if message.get("jsonrpc") != "2.0":
            send_error(request_id, INVALID_REQUEST, 'Invalid Request: "jsonrpc" must be "2.0"')
            return

        method = message.get("method")
        if not isinstance(method, str):
            send_error(request_id, INVALID_REQUEST, 'Invalid Request: "method" must be a string')
            return

        if "id" not in message:
            self.handle_notification(method)
            return

        if request_id is None:
            send_error(None, INVALID_REQUEST, 'Invalid Request: "id" must be a string or an integer')
            return

        try:
            result = self.dispatch(method, message.get("params", {}))
        except RPCError as error:
            send_error(request_id, error.code, error.message)
            return
        except Exception as error:
            # Anything else that goes wrong, such as a file that can't be opened, must not stop the server.
            send_error(request_id, INTERNAL_ERROR, f"Internal error: {error}")
            return

        send({"jsonrpc": "2.0", "id": request_id, "result": result})

    def handle_notification(self, method):
        if method == "notifications/initialized" and self.answered_initialize:
            self.initialized = True

    def dispatch(self, method, params):
        handler = self.methods.get(method)
        if handler is None:
            raise RPCError(METHOD_NOT_FOUND, f"Method not found: {method}")
        if not self.initialized and method not in ("initialize", "ping"):
            raise RPCError(INVALID_REQUEST, "The server isn't initialized yet")
        if not isinstance(params, dict):
            raise RPCError(INVALID_PARAMS, '"params" must be an object')
        return handler(params)

    def ping(self, params):
        return {}

    def initialize(self, params):
        self.answered_initialize = True
        return {
            "protocolVersion": PROTOCOL_VERSION,
            "capabilities": {"tools": {}, "resources": {}, "prompts": {}},
            "serverInfo": {"name": "mcp-server", "version": "0.1.0"},
        }

    def list_tools(self, params):
        return {"tools": TOOLS}

    def call_tool(self, params):
        name = params.get("name")
        if not isinstance(name, str):
            raise RPCError(INVALID_PARAMS, '"name" must be a string')
        tool = next((tool for tool in TOOLS if tool["name"] == name), None)
        if tool is None:
            raise RPCError(INVALID_PARAMS, f"Unknown tool: {name}")
        arguments = params.get("arguments", {})
        if not isinstance(arguments, dict):
            raise RPCError(INVALID_PARAMS, '"arguments" must be an object')

        problems = validate_arguments(tool["inputSchema"], arguments)
        if problems:
            return tool_error("; ".join(problems))

        try:
            text = self.tools[name](arguments)
        except ToolError as error:
            return tool_error(str(error))
        return {"content": [{"type": "text", "text": text}], "isError": False}

    def resolve(self, path):
        full_path = os.path.realpath(os.path.join(self.root, path))
        if os.path.commonpath([self.root, full_path]) != self.root:
            raise ToolError(f"{path} is outside the shared folder")
        return full_path

    def read_text_file(self, arguments):
        path = arguments["path"]
        try:
            with open(self.resolve(path), encoding="utf-8", errors="replace", newline="") as file:
                return file.read()
        except OSError as error:
            raise ToolError(f"Can't read {path}: {error.strerror}")
        except ValueError as error:
            # Python raises this for a path that can't exist, such as one with a null character.
            raise ToolError(f"Can't read {path}: {error}")

    def file_names(self):
        with os.scandir(self.root) as entries:
            # A link can lead outside the shared folder, so links are left out.
            return sorted(entry.name for entry in entries if entry.is_file(follow_symlinks=False))

    def find_in_files(self, arguments):
        query = arguments["query"]
        matches = []
        for name in self.file_names():
            with open(os.path.join(self.root, name), encoding="utf-8", errors="replace", newline="\n") as file:
                for number, line in enumerate(file, start=1):
                    line = line.removesuffix("\n")
                    if query in line:
                        matches.append(f"{name}:{number}:{line}")
        return "\n".join(matches)

    def resource_paths(self):
        return {"file://" + os.path.join(self.root, name): name for name in self.file_names()}

    def list_resources(self, params):
        return {
            "resources": [
                {"uri": uri, "name": name, "mimeType": "text/plain"} for uri, name in self.resource_paths().items()
            ]
        }

    def read_resource(self, params):
        uri = params.get("uri")
        if not isinstance(uri, str):
            raise RPCError(INVALID_PARAMS, '"uri" must be a string')
        name = self.resource_paths().get(uri)
        if name is None:
            raise RPCError(RESOURCE_NOT_FOUND, f"Resource not found: {uri}")
        with open(os.path.join(self.root, name), encoding="utf-8", errors="replace", newline="") as file:
            text = file.read()
        return {"contents": [{"uri": uri, "mimeType": "text/plain", "text": text}]}

    def list_prompts(self, params):
        return {"prompts": PROMPTS}

    def get_prompt(self, params):
        if params.get("name") != "summarize_file":
            raise RPCError(INVALID_PARAMS, f"Unknown prompt: {params.get('name')}")
        arguments = params.get("arguments", {})
        path = arguments.get("path") if isinstance(arguments, dict) else None
        if not isinstance(path, str):
            raise RPCError(INVALID_PARAMS, "Missing required argument: path")
        try:
            text = self.read_text_file({"path": path})
        except ToolError as error:
            raise RPCError(INVALID_PARAMS, str(error))
        return {
            "description": f"Summarize {path}",
            "messages": [
                {
                    "role": "user",
                    "content": {"type": "text", "text": f"Please summarize the file {path}:\n\n{text}"},
                }
            ],
        }


def tool_error(message):
    return {"content": [{"type": "text", "text": message}], "isError": True}


def main():
    # You can use print statements as follows for debugging, they'll be visible when running tests.
    print("Logs from your program will appear here!", file=sys.stderr)

    server = Server(sys.argv[1])
    for line in sys.stdin:
        if line.strip():
            server.handle_line(line)


if __name__ == "__main__":
    main()
