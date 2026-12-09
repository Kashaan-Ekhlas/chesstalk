import { StatePanel } from "@/components/StatePanel";

export default function NotFound() {
  return (
    <div className="mx-auto max-w-content px-4 py-16 sm:px-6">
      <StatePanel
        kind="not_found"
        message="That page is not on this board. Check the address, or start from the home page."
      />
    </div>
  );
}
