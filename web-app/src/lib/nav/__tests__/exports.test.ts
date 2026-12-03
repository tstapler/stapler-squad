/** The public surface of `@/lib/nav` is an allow-list, so a file dropped into this directory cannot leak router internals through index.ts. */
const facade = jest.requireActual<Record<string, unknown>>("../index");

const ALLOWED = [
  "assignLocation",
  "Link",
  "Redirect",
  "enumParam",
  "intParam",
  "pushHistoryMarker",
  "pushTrayEntry",
  "replaceHash",
  "stringParam",
  "useReplaceSearch",
  "usePathname",
  "useRouter",
  "useSearchParams",
].sort();

const FORBIDDEN = ["createAppRouter", "AppRouterProvider", "createBrowserRouter", "RouterProvider", "Outlet"];

it("assignLocation_should_BeExportedAndRecordedInMemoryImpl_When_FacadeContractRuns", () => {
  const memory = jest.requireActual<{ assignLocation: (p: string) => void; assignedLocations: string[] }>("../impl.memory");
  memory.assignedLocations.length = 0;
  memory.assignLocation("/login");
  expect(typeof facade.assignLocation).toBe("function");
  expect(memory.assignedLocations).toEqual(["/login"]);
  memory.assignedLocations.length = 0;
});

it("navFacade_should_ExportAssignLocation_When_ContractTestRuns", () => {
  expect(Object.keys(facade)).toContain("assignLocation");
});

it("exports exactly the facade names and parsers", () => {
  expect(Object.keys(facade).sort()).toEqual(ALLOWED);
});

it.each(FORBIDDEN)("does not export %s", (name) => {
  expect(facade).not.toHaveProperty(name);
});
