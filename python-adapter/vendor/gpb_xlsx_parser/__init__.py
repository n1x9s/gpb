"""Local XLSX facts and cautious candidate extraction."""
from .parser import parse, ParserError
from .precheck import precheck, load_rules
__version__ = '0.1.0'
__all__ = ['parse', 'ParserError', 'precheck', 'load_rules']
