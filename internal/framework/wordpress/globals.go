package wordpress

// globals are the types of the global variables WordPress core sets up, as
// core's own `@global` tags give them, with fully qualified names, for
// `global $wpdb;` and its kind. Only those core always creates are listed,
// not a variable a single admin screen happens to share through `global`.
// $wp_object_cache is left out: an object-cache.php drop-in (Redis,
// Memcached) declares its own WP_Object_Cache in place of core's, with other
// members.
var globals = map[string]string{
	"$wpdb":                   "\\wpdb",
	"$wp":                     "\\WP",
	"$wp_query":               "\\WP_Query",
	"$wp_the_query":           "\\WP_Query",
	"$wp_rewrite":             "\\WP_Rewrite",
	"$wp_roles":               "\\WP_Roles",
	"$wp_locale":              "\\WP_Locale",
	"$wp_locale_switcher":     "\\WP_Locale_Switcher",
	"$wp_textdomain_registry": "\\WP_Textdomain_Registry",
	"$wp_filesystem":          "\\WP_Filesystem_Base",
	"$wp_scripts":             "\\WP_Scripts",
	"$wp_styles":              "\\WP_Styles",
	"$wp_embed":               "\\WP_Embed",
	"$wp_widget_factory":      "\\WP_Widget_Factory",
	"$wp_customize":           "\\WP_Customize_Manager",
	"$wp_admin_bar":           "\\WP_Admin_Bar",
	"$current_screen":         "\\WP_Screen",
	"$current_user":           "\\WP_User",
	"$current_site":           "\\WP_Network",
	"$current_blog":           "\\WP_Site",
	"$post":                   "\\WP_Post",
	"$comment":                "\\WP_Comment",
	"$wp_filter":              "array<string, \\WP_Hook>",
	"$wp_post_types":          "array<string, \\WP_Post_Type>",
	"$wp_taxonomies":          "array<string, \\WP_Taxonomy>",
	"$wp_version":             "string",
	"$wp_db_version":          "int",
	"$table_prefix":           "string",
	"$pagenow":                "string",
	"$blog_id":                "int",
}

// GlobalType returns the PHPDoc type of the WordPress global variable name
// (with its `$`), or "" when WordPress has no such global.
func GlobalType(name string) string {
	return globals[name]
}
