{{- .Title | replaceRE "\n" " " | printf "# %s" }}

{{ .Description }}.
{{ with site.GetPage "/getting-started" }}
[Get started]({{ .Permalink }})
{{ end }}
{{- range .Site.Sections }}
- [{{ .Title }}]({{ .Permalink }}){{ with .Description }}: {{ . }}{{ end }}
{{- end }}
