# MCP tools

Generated from the tool registry (`internal/mcp/testdata/tools_golden/`). Regenerate after adding or changing a tool; do not edit by hand.

| Mode | Tools | For |
|---|---|---|
| `hyperfocused` (default) | 1 | One universal `SAP` tool; the action and target go in its arguments. Smallest context cost. This is what the hub serves. |
| `focused` | 98 | One tool per operation, the common set. |
| `expert` | 148 | Everything, including low-level and destructive operations. |

## The `SAP` tool (hyperfocused)

`SAP(action, target, params)`. `SAP(action="help")` lists the actions, `SAP(action="help", target="<topic>")` explains one. Help topics: `analyze`, `create`, `debug`, `delete`, `edit`, `grep`, `i18n`, `info`, `lint`, `overview`, `query`, `read`, `revisions`, `rfc`, `search`, `system`, `test`, `tips`.

## Focused mode (98 tools)

| Tool | What it does |
|---|---|
| `AMDPDebuggerResume` | Get current AMDP debug session status. |
| `AMDPDebuggerStart` | Start an AMDP (HANA SQLScript) debug session with persistent goroutine. |
| `AMDPDebuggerStep` | Perform a step operation in the AMDP debugger. |
| `AMDPDebuggerStop` | Stop the AMDP debug session and terminate the background goroutine. |
| `AMDPGetBreakpoints` | Get all breakpoints registered in the current AMDP debug session. |
| `AMDPGetVariables` | Get variable values during AMDP debugging. |
| `AMDPSetBreakpoint` | Set a breakpoint in AMDP (SQLScript) code. |
| `Activate` | Activate an ABAP object |
| `ActivatePackage` | Activate all inactive objects. |
| `AnalyzeABAPCode` | Analyze ABAP source code for quality, performance, security, and robustness issues using the native Go abaplint engine. |
| `AnalyzeCallGraph` | Counts over one object's references. |
| `CallRFC` | Call a function module via WebSocket (ZADT_VSP). |
| `CheckBoundaries` | Analyze package boundary violations. |
| `CloneObject` | Copy an ABAP object to a new name. |
| `CompareCallGraphs` | Compare an object's recorded references with an actual execution trace. |
| `CompareLanguages` | Compare the text content of an ABAP object in two languages. |
| `CompareSource` | Compare source code of two objects and return unified diff. |
| `CompareVersions` | Compare two versions of an ABAP object with unified diff. |
| `CreatePackage` | Create a new ABAP package. |
| `CreateTable` | Create a DDIC transparent table from a simple JSON definition. |
| `DebuggerAttach` | Attach to a debuggee that has hit a breakpoint. |
| `DebuggerDetach` | Detach from the current debug session and release the debuggee. |
| `DebuggerGetStack` | Get the current call stack during a debug session. |
| `DebuggerGetVariables` | Read variables at the current stop. |
| `DebuggerListen` | Wait for a debuggee to hit a breakpoint, attach to it, and report where it stopped. |
| `DebuggerStep` | Perform a step operation in the debugger. |
| `DeleteBreakpoint` | Delete a breakpoint by ID, or pass 'all' to remove every breakpoint this session registered. |
| `DeployZip` | Deploy objects from an embedded abapGit-format ZIP to a SAP package. |
| `EditSource` | Surgical string replacement on ABAP source code. |
| `ExportToFile` | Export ABAP object from SAP system to local file. |
| `FindDefinition` | Navigate to the definition of a symbol at a given position in source code |
| `FindReferences` | Find all references to an ABAP object or symbol |
| `GetAPIReleaseState` | Check API release state for S/4HANA Clean Core / ABAP Cloud compatibility. |
| `GetAbapHelp` | Get ABAP keyword documentation. |
| `GetAsyncResult` | Get result of an async task by ID. |
| `GetBreakpoints` | List the breakpoints this session registered. |
| `GetCDSDependencies` | Retrieve CDS view FORWARD dependencies (tables/views this CDS reads FROM). |
| `GetCDSElementInfo` | Retrieve metadata for all elements (fields) of a CDS view. |
| `GetCDSImpactAnalysis` | Retrieve CDS view REVERSE dependencies (where-used / downstream consumers). |
| `GetCallGraph` | Who calls this ABAP object, and what it calls. |
| `GetCalleesOf` | What this ABAP object's code reaches, from the CROSS and WBCROSSGT cross-reference tables. |
| `GetCallersOf` | Who references this ABAP object, from the where-used list behind SE84. |
| `GetCheckRunResults` | Get detailed results for a specific check run. |
| `GetClassInfo` | Get class metadata without full source. |
| `GetCodeCoverage` | Run ABAP Unit tests with code coverage enabled. |
| `GetConnectionInfo` | Get current MCP connection info. |
| `GetContext` | Analyze ABAP source dependencies and return compressed public API contracts (prologue). |
| `GetDataElementLabels` | Get the text labels (short/medium/long/heading) of a data element in a specific language. |
| `GetDump` | Get one runtime error in detail. |
| `GetFeatures` | Probe SAP system for available features. |
| `GetFunctionGroup` | Retrieve ABAP Function Group source code |
| `GetInactiveObjects` | Get all inactive objects for the current user - objects that have been modified but not yet activated |
| `GetInstalledComponents` | List installed software components with version information |
| `GetMessageClassTexts` | Get all messages of a message class in a specific language. |
| `GetMessages` | Get all messages from an ABAP message class (SE91). |
| `GetObjectStructure` | Get object explorer tree structure. |
| `GetObjectTextsInLanguage` | Get the source/content of an ABAP object in a specific language. |
| `GetPackage` | Retrieve ABAP package details. |
| `GetRevisionSource` | Get source code of a specific version of an ABAP object. |
| `GetRevisions` | List version history (revisions) of an ABAP object. |
| `GetSQLTraceState` | Check if SQL trace (ST05) is currently active. |
| `GetSource` | Unified tool for reading ABAP source code across different object types. |
| `GetSystemInfo` | Get SAP system information (system ID, release, kernel, database) |
| `GetTable` | Retrieve ABAP table structure |
| `GetTableContents` | Retrieve contents of an ABAP table. |
| `GetTextElements` | Get program text elements (selection texts and text symbols). |
| `GetTextPool` | Get the text pool (text elements/symbols) of a program in a specific language. |
| `GetTrace` | Evaluate an ABAP runtime trace. |
| `GetTransport` | Get detailed transport information including objects and tasks. |
| `GetVariants` | Get list of available variants for a report program. |
| `GitExport` | Export ABAP objects as abapGit-compatible ZIP. |
| `GitTypes` | Get list of supported abapGit object types. |
| `GrepObjects` | Unified tool for searching regex patterns in single or multiple ABAP objects. |
| `GrepPackages` | Unified tool for searching regex patterns across single or multiple packages with optional recursive subpackage search. |
| `ImportFromFile` | Import ABAP object from local file into SAP system. |
| `InstallZADTVSP` | Deploy ZADT_VSP WebSocket handler to SAP system. |
| `ListDependencies` | List embedded dependency packages (abapGit editions and other optional dependencies) and whether each is available for DeployZip or `sca-m install abapgit`. |
| `ListDumps` | List runtime errors (short dumps) from the SAP system, newest first. |
| `ListSQLTraces` | List SQL trace files from ST05. |
| `ListTraces` | List ABAP runtime traces (profiler results) with their state, aggregation, size and runtime. |
| `ListTransports` | List transport requests of a user as flat rows. |
| `MoveObject` | Move an ABAP object to a different package. |
| `PrettyPrint` | Format ABAP source code using the pretty printer |
| `RunATCCheck` | Run ATC (ABAP Test Cockpit) code quality check on an object. |
| `RunQuery` | Execute a freestyle SQL query against the SAP database. |
| `RunReport` | Execute an ABAP selection-screen report with parameters or variant. |
| `RunReportAsync` | Start report execution in background. |
| `RunUnitTests` | Run ABAP Unit tests for an object. |
| `SAP` | SAP ABAP development. |
| `SearchObject` | Search for ABAP objects using quick search |
| `SetBreakpoint` | Set an external breakpoint through SAP's ADT resources. |
| `SetTextElements` | Set program text elements (selection texts, text symbols, and heading texts). |
| `SyntaxCheck` | Check ABAP source code for syntax errors |
| `TraceExecution` | COMPOSITE RCA TOOL: Performs traced execution analysis. |
| `UI5GetApp` | Get details of a UI5/Fiori BSP application including file structure. |
| `UI5GetFileContent` | Get content of a specific file within a UI5/Fiori BSP application. |
| `UI5ListApps` | List UI5/Fiori BSP applications. |
| `WriteSource` | Unified tool for writing ABAP source code with automatic create/update detection. |

## Expert mode adds (50)

| Tool | What it does |
|---|---|
| `ActivateMultiple` | Activate multiple ABAP objects in a single ADT request, resolving mutual dependencies between them (same behaviour as Eclipse ADT). |
| `AssignIAMAppToCatalog` | Assign an IAM app to a business catalog by creating the assignment object (ADT type SIA7), then activate it. |
| `CodeCompletion` | Get code completion suggestions at a position in source code |
| `CreateAndActivateProgram` | Create a new program with source code and activate it (Create -> Lock -> Update -> Unlock -> Activate) |
| `CreateBusinessCatalog` | Create an IAM business catalog (ADT type SIA1) and assign IAM apps to it. |
| `CreateClassWithTests` | Create a new class with unit tests and run them (Create -> Lock -> Update -> CreateTestInclude -> UpdateTest -> Unlock -> Activate -> RunTests) |
| `CreateIAMApp` | Create an IAM app (ADT type SIA6), activate and publish it locally. |
| `CreateObject` | Create a new ABAP object. |
| `CreateTestInclude` | Create the test classes include for a class (required before writing test code) |
| `CreateTransport` | Create a new transport request. |
| `DeleteObject` | Delete an ABAP object (requires lock) |
| `DeleteTransport` | Delete a transport request. |
| `DeployFromFile` | ✅ RECOMMENDED - Smart deploy from file. |
| `ExecuteABAP` | Execute arbitrary ABAP code via unit test wrapper. |
| `GetATCCustomizing` | Get ATC system configuration including default check variant and exemption reasons |
| `GetClass` | Retrieve ABAP class source code |
| `GetClassComponents` | Get the structure of a class - lists all methods, attributes, events, and other components with their visibility and properties |
| `GetClassInclude` | Retrieve source code of a class include (definitions, implementations, macros, testclasses) |
| `GetFunction` | Retrieve ABAP Function Module source code |
| `GetInclude` | Retrieve ABAP Include Source Code |
| `GetInterface` | Retrieve ABAP interface source code |
| `GetPrettyPrinterSettings` | Get the current pretty printer (code formatter) settings |
| `GetProgram` | Retrieve ABAP program source code |
| `GetStructure` | Retrieve ABAP Structure |
| `GetTransaction` | Retrieve ABAP transaction details |
| `GetTransportInfo` | Get transport information for an ABAP object (requires --enable-transports flag). |
| `GetTypeHierarchy` | Get the type hierarchy (supertypes or subtypes) for a class/interface |
| `GetTypeInfo` | Retrieve ABAP type information |
| `GetUserTransports` | Get the transport requests of a user from the transport organizer (requires --enable-transports). |
| `GraphStats` | Extract dependency statistics from ABAP source code using embedded parser. |
| `GrepObject` | Search for regex pattern in a single ABAP object's source code. |
| `GrepPackage` | Search for regex pattern across all source objects in an ABAP package. |
| `LockObject` | Acquire an edit lock on an ABAP object |
| `PublishServiceBinding` | Publish a service binding to make it available as OData service |
| `RecoverFailedCreate` | Recover a zombie object left behind by an earlier failed CreateObject. |
| `ReleaseTransport` | Release a transport request. |
| `RenameObject` | Rename ABAP object by creating copy with new name and deleting old one. |
| `SaveToFile` | Save ABAP object source to local file (SAP → File). |
| `SetPrettyPrinterSettings` | Update the pretty printer (code formatter) settings |
| `UI5CreateApp` | Create a new UI5/Fiori BSP application. |
| `UI5DeleteApp` | Delete a UI5/Fiori BSP application. |
| `UI5DeleteFile` | Delete a file from a UI5/Fiori BSP application. |
| `UI5UploadFile` | Upload a file to a UI5/Fiori BSP application. |
| `UnlockObject` | Release an edit lock on an ABAP object |
| `UnpublishServiceBinding` | Unpublish a service binding |
| `UpdateClassInclude` | Update source code of a class include (requires lock on parent class) |
| `UpdateSource` | Write source code to an ABAP object (requires lock) |
| `WriteClass` | Update an existing class with syntax check and activation (Lock -> SyntaxCheck -> Update -> Unlock -> Activate) |
| `WriteMessageClassTexts` | Update message class texts in a specific language. |
| `WriteProgram` | Update an existing program with syntax check and activation (Lock -> SyntaxCheck -> Update -> Unlock -> Activate) |
