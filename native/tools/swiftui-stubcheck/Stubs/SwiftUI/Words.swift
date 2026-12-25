// The direction text is read in (SelectableText.swift, D419).
public enum LayoutDirection: Hashable, Sendable { case leftToRight, rightToLeft }
extension EnvironmentValues {
    public var layoutDirection: LayoutDirection { get { .leftToRight } set {} }
}
