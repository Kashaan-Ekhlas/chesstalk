interface SearchFormProps {
  defaultValue?: string;
  id?: string;
  label?: string;
  buttonLabel?: string;
  compact?: boolean;
}

export function SearchForm({
  defaultValue = "",
  id = "username",
  label = "Chess.com username",
  buttonLabel = "Analyse",
  compact = false,
}: SearchFormProps) {
  return (
    <form
      action="/player"
      method="get"
      className={`flex flex-col gap-3 ${compact ? "sm:flex-row" : "sm:flex-row"}`}
    >
      <div className="flex-1">
        {!compact ? (
          <label
            htmlFor={id}
            className="mb-1.5 block font-display text-sm tracking-wide text-egghead"
          >
            {label}
          </label>
        ) : (
          <label htmlFor={id} className="sr-only">
            {label}
          </label>
        )}
        <input
          id={id}
          name="username"
          required
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={25}
          minLength={2}
          pattern="[A-Za-z0-9_-]{2,25}"
          title="2 to 25 letters, digits, underscores or hyphens"
          defaultValue={defaultValue}
          placeholder="Chess.com username"
          aria-describedby={`${id}-hint`}
          className="h-14 w-full rounded-panel border-2 border-brass bg-egghead px-4 text-liquorice placeholder:text-brass/75 focus:border-liquorice focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-glaze-bright"
        />
      </div>
      <div className={compact ? "sm:pt-0" : "sm:pt-[1.85rem]"}>
        <button
          type="submit"
          className="h-14 w-full rounded-panel border-2 border-liquorice bg-glaze px-7 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none sm:w-auto"
        >
          {buttonLabel}
        </button>
      </div>
      <p id={`${id}-hint`} className="sr-only">
        2 to 25 letters, digits, underscores or hyphens. Public Chess.com
        profiles only.
      </p>
    </form>
  );
}
